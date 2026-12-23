package workspaceinfra

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspace/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

const (
	defaultMaxSearchMatches = 150
	maxSearchFileBytes      = 1024 * 1024
	maxWriteFileBytes       = 4 * 1024 * 1024
)

var (
	_ workspace.FileWriterPort = FSAdapter{}
	_ workspace.FileSearchPort = FSAdapter{}
)

// WriteFile atomically saves text content to a containment-checked path inside
// rootDir, refusing writes outside rootDir or into .git metadata.
func (f FSAdapter) WriteFile(ctx context.Context, rootDir, relPath, content string) (workspace.FileContent, error) {
	if err := ctx.Err(); err != nil {
		return workspace.FileContent{}, err
	}
	if strings.TrimSpace(relPath) == "" {
		return workspace.FileContent{}, fmt.Errorf("%w: file path is required", workspace.ErrInvalidRequest)
	}
	if len(content) > maxWriteFileBytes {
		return workspace.FileContent{}, fmt.Errorf("%w: file content exceeds %d bytes", workspace.ErrInvalidRequest, maxWriteFileBytes)
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	decision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
	})
	if decision.Kind != rules.PathAllowed || decision.Normalized == "" {
		return workspace.FileContent{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, decision.Reason)
	}
	if decision.Normalized == ".git" || strings.HasPrefix(decision.Normalized, ".git/") {
		return workspace.FileContent{}, fmt.Errorf("%w: refusing to write inside .git directory", workspace.ErrPathDenied)
	}

	target := filepath.Join(canonRoot, filepath.FromSlash(decision.Normalized))
	parentDir := filepath.Dir(target)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return workspace.FileContent{}, fmt.Errorf("create parent directory: %w", err)
	}
	canonParent, err := canonicalizeAnyPath(parentDir)
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("resolve parent directory: %w", err)
	}
	parentDecision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: filepath.ToSlash(filepath.Dir(decision.Normalized)),
		ResolvedTarget:    canonParent,
	})
	if parentDecision.Kind != rules.PathAllowed {
		return workspace.FileContent{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, parentDecision.Reason)
	}

	// Preserve existing file mode when overwriting an existing file.
	perm := os.FileMode(0o644)
	if info, statErr := os.Stat(target); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			canonTarget, rerr := canonicalizeAnyPath(target)
			if rerr != nil {
				return workspace.FileContent{}, fmt.Errorf("%w: unreadable symlink target", workspace.ErrPathDenied)
			}
			d := rules.DecidePathContainment(rules.PathContainmentFacts{
				CanonicalRoot:     canonRoot,
				RequestedRelative: relPath,
				ResolvedTarget:    canonTarget,
			})
			if d.Kind != rules.PathAllowed {
				return workspace.FileContent{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, d.Reason)
			}
		}
		if info.IsDir() {
			return workspace.FileContent{}, fmt.Errorf("%w: target path is a directory", workspace.ErrInvalidRequest)
		}
		perm = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(canonParent, ".conduit-edit-*")
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return workspace.FileContent{}, fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return workspace.FileContent{}, fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return workspace.FileContent{}, fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return workspace.FileContent{}, fmt.Errorf("close temp file: %w", err)
	}
	finalTarget := filepath.Join(canonParent, filepath.Base(decision.Normalized))
	if err := os.Rename(tmpPath, finalTarget); err != nil {
		return workspace.FileContent{}, fmt.Errorf("commit file save: %w", err)
	}
	cleanupTmp = false
	return f.ReadFile(ctx, canonRoot, decision.Normalized)
}

// SearchFiles performs a fast, bounded case-insensitive text search across
// source files in rootDir, skipping .git, dependencies, and binary files.
func (f FSAdapter) SearchFiles(ctx context.Context, rootDir, query string, maxMatches int) (workspace.SearchResponse, error) {
	if err := ctx.Err(); err != nil {
		return workspace.SearchResponse{}, err
	}
	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return workspace.SearchResponse{}, fmt.Errorf("%w: search query is required", workspace.ErrInvalidRequest)
	}
	if maxMatches <= 0 || maxMatches > 300 {
		maxMatches = defaultMaxSearchMatches
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.SearchResponse{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}

	needleLower := strings.ToLower(cleanQuery)
	matches := make([]workspace.SearchMatch, 0, 32)
	truncated := false

	_ = filepath.WalkDir(canonRoot, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || ctx.Err() != nil {
			return nil
		}
		if truncated {
			return filepath.SkipAll
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || shouldCollapseByDefault(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || name == ".DS_Store" {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxSearchFileBytes {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
			return nil
		}
		rel, err := filepath.Rel(canonRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			idx := strings.Index(strings.ToLower(line), needleLower)
			if idx < 0 {
				continue
			}
			preview := strings.TrimSpace(line)
			if len(preview) > 220 {
				preview = preview[:220] + "…"
			}
			matches = append(matches, workspace.SearchMatch{
				Path:    relSlash,
				Line:    lineNo,
				Column:  idx + 1,
				Preview: preview,
			})
			if len(matches) >= maxMatches {
				truncated = true
				return filepath.SkipAll
			}
		}
		return nil
	})

	return workspace.SearchResponse{
		Query:     cleanQuery,
		RootPath:  canonRoot,
		Matches:   matches,
		Truncated: truncated,
	}, nil
}

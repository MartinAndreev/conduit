// Package workspaceinfra implements bounded filesystem tree/file reading and
// live Git changes/diff inspection for Conduit's Workbench UI.
package workspaceinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspace/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

// FSAdapter reads worktree file trees and bounded file previews with strict
// canonical containment checks.
type FSAdapter struct {
	MaxPreviewBytes int64
	MaxTreeEntries  int
}

var _ workspace.FilesystemPort = FSAdapter{}

func (f FSAdapter) maxPreviewBytes() int64 {
	if f.MaxPreviewBytes > 0 {
		return f.MaxPreviewBytes
	}
	return workspace.DefaultMaxPreviewBytes
}

func (f FSAdapter) maxTreeEntries() int {
	if f.MaxTreeEntries > 0 {
		return f.MaxTreeEntries
	}
	return workspace.DefaultMaxTreeEntries
}

// ListTree walks a bounded directory subtree inside rootDir.
func (f FSAdapter) ListTree(ctx context.Context, rootDir, relPath string, maxDepth int) (workspace.FileTreeResponse, error) {
	if err := ctx.Err(); err != nil {
		return workspace.FileTreeResponse{}, err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.FileTreeResponse{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	decision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
	})
	if decision.Kind != rules.PathAllowed {
		return workspace.FileTreeResponse{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, decision.Reason)
	}

	target := canonRoot
	if decision.Normalized != "" {
		target = filepath.Join(canonRoot, filepath.FromSlash(decision.Normalized))
	}
	canonTarget, err := worktreeinfra.CanonicalizeExistingPath(ctx, target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workspace.FileTreeResponse{}, fmt.Errorf("%w: %s", workspace.ErrNotFound, decision.Normalized)
		}
		return workspace.FileTreeResponse{}, fmt.Errorf("resolve directory %q: %w", decision.Normalized, err)
	}
	resolvedDecision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
		ResolvedTarget:    canonTarget,
	})
	if resolvedDecision.Kind != rules.PathAllowed {
		return workspace.FileTreeResponse{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, resolvedDecision.Reason)
	}
	info, err := os.Stat(canonTarget)
	if err != nil {
		return workspace.FileTreeResponse{}, fmt.Errorf("stat directory %q: %w", decision.Normalized, err)
	}
	if !info.IsDir() {
		return workspace.FileTreeResponse{}, fmt.Errorf("%w: path is not a directory", workspace.ErrInvalidRequest)
	}

	if maxDepth <= 0 {
		maxDepth = workspace.DefaultTreeDepth
	}
	if maxDepth > 8 {
		maxDepth = 8
	}

	entries, truncated, err := f.walkTreeBFS(ctx, canonRoot, canonTarget, decision.Normalized, maxDepth)
	if err != nil {
		return workspace.FileTreeResponse{}, err
	}
	return workspace.FileTreeResponse{
		RootPath:  canonRoot,
		BasePath:  decision.Normalized,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}

type treeQueueItem struct {
	absDir string
	relDir string
	depth  int
	parent *workspace.TreeEntry
}

// walkTreeBFS traverses directories level-by-level (breadth-first) so large
// subdirectories never starve sibling folders or root-level files of the entry
// budget. Directories that are collapsed by default or hit the budget remain
// marked HasChildren=true so the UI can lazy-load them on expand.
func (f FSAdapter) walkTreeBFS(ctx context.Context, canonRoot, rootAbs, rootRel string, maxDepth int) ([]*workspace.TreeEntry, bool, error) {
	maxEntries := f.maxTreeEntries()
	var rootEntries []*workspace.TreeEntry
	count := 0
	truncated := false

	queue := []treeQueueItem{{absDir: rootAbs, relDir: rootRel, depth: 0, parent: nil}}

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		item := queue[0]
		queue = queue[1:]

		if item.depth > 0 && count >= maxEntries {
			truncated = true
			if item.parent != nil {
				item.parent.HasChildren = true
			}
			continue
		}

		dirEntries, err := os.ReadDir(item.absDir)
		if err != nil {
			if item.depth == 0 {
				return nil, false, fmt.Errorf("read directory %q: %w", item.relDir, err)
			}
			continue
		}
		sort.Slice(dirEntries, func(i, j int) bool {
			di, dj := dirEntries[i].IsDir(), dirEntries[j].IsDir()
			if di != dj {
				return di
			}
			return strings.ToLower(dirEntries[i].Name()) < strings.ToLower(dirEntries[j].Name())
		})

		children := make([]*workspace.TreeEntry, 0, len(dirEntries))
		for _, de := range dirEntries {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			name := de.Name()
			if name == ".git" || name == ".DS_Store" {
				continue
			}
			if count >= maxEntries {
				truncated = true
				break
			}

			childRel := name
			if item.relDir != "" {
				childRel = item.relDir + "/" + name
			}
			childAbs := filepath.Join(item.absDir, name)

			// Skip symlinks pointing outside the canonical root.
			if de.Type()&os.ModeSymlink != 0 {
				resolved, rerr := canonicalizeAnyPath(childAbs)
				if rerr != nil {
					continue
				}
				d := rules.DecidePathContainment(rules.PathContainmentFacts{
					CanonicalRoot:     canonRoot,
					RequestedRelative: childRel,
					ResolvedTarget:    resolved,
				})
				if d.Kind != rules.PathAllowed {
					continue
				}
			}

			info, ierr := de.Info()
			if ierr != nil {
				continue
			}

			count++
			if de.IsDir() {
				node := &workspace.TreeEntry{
					Name:        name,
					Path:        childRel,
					Kind:        workspace.EntryDir,
					ModTime:     info.ModTime().UTC(),
					HasChildren: true,
				}
				children = append(children, node)
				if item.depth+1 < maxDepth && !shouldCollapseByDefault(name) {
					queue = append(queue, treeQueueItem{
						absDir: childAbs,
						relDir: childRel,
						depth:  item.depth + 1,
						parent: node,
					})
				}
			} else {
				children = append(children, &workspace.TreeEntry{
					Name:      name,
					Path:      childRel,
					Kind:      workspace.EntryFile,
					SizeBytes: info.Size(),
					ModTime:   info.ModTime().UTC(),
				})
			}
		}

		if item.parent == nil {
			rootEntries = children
		} else {
			item.parent.Children = children
			item.parent.HasChildren = len(children) > 0
		}
	}

	return rootEntries, truncated, nil
}

func shouldCollapseByDefault(dirName string) bool {
	switch dirName {
	case "node_modules", ".pnpm-store", "vendor", "dist", "build", ".next", "target", ".turbo", ".idea",
		".worktrees", "cache", ".cache", "coverage", "__pycache__", ".venv", "venv", ".nuxt", ".svelte-kit", ".output", "tmp":
		return true
	default:
		return false
	}
}

// ReadFile reads one containment-checked, size-bounded file preview.
func (f FSAdapter) ReadFile(ctx context.Context, rootDir, relPath string) (workspace.FileContent, error) {
	if err := ctx.Err(); err != nil {
		return workspace.FileContent{}, err
	}
	if strings.TrimSpace(relPath) == "" {
		return workspace.FileContent{}, fmt.Errorf("%w: file path is required", workspace.ErrInvalidRequest)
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

	target := filepath.Join(canonRoot, filepath.FromSlash(decision.Normalized))
	canonTarget, err := canonicalizeAnyPath(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workspace.FileContent{}, fmt.Errorf("%w: %s", workspace.ErrNotFound, decision.Normalized)
		}
		return workspace.FileContent{}, fmt.Errorf("resolve file %q: %w", decision.Normalized, err)
	}
	resolvedDecision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
		ResolvedTarget:    canonTarget,
	})
	if resolvedDecision.Kind != rules.PathAllowed {
		return workspace.FileContent{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, resolvedDecision.Reason)
	}

	file, err := os.Open(canonTarget)
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("open file %q: %w", decision.Normalized, err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("stat file %q: %w", decision.Normalized, err)
	}

	maxBytes := f.maxPreviewBytes()
	out := workspace.FileContent{
		Path:      decision.Normalized,
		Name:      filepath.Base(decision.Normalized),
		Language:  DetectLanguage(decision.Normalized),
		SizeBytes: info.Size(),
		ModTime:   info.ModTime().UTC(),
	}

	if !info.Mode().IsRegular() {
		d := rules.DecideFilePreview(rules.FilePreviewFacts{IsRegular: false})
		out.Preview = d.Kind
		out.Reason = d.Reason
		return out, nil
	}
	if info.Size() > maxBytes {
		d := rules.DecideFilePreview(rules.FilePreviewFacts{
			IsRegular: true,
			SizeBytes: info.Size(),
			MaxBytes:  maxBytes,
		})
		out.Preview = d.Kind
		out.Reason = d.Reason
		return out, nil
	}

	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return workspace.FileContent{}, fmt.Errorf("read file %q: %w", decision.Normalized, err)
	}
	previewDecision := rules.DecideFilePreview(rules.FilePreviewFacts{
		IsRegular: true,
		SizeBytes: int64(len(data)),
		MaxBytes:  maxBytes,
		Sample:    data,
	})
	out.Preview = previewDecision.Kind
	out.Reason = previewDecision.Reason
	if previewDecision.Kind == rules.PreviewText {
		text := string(data)
		out.Content = text
		sum := sha256.Sum256(data)
		out.ContentHash = "sha256:" + hex.EncodeToString(sum[:])
		if out.Language == "text" {
			out.Language = DetectLanguageFromContent(decision.Normalized, text)
		}
		if text == "" {
			out.LineCount = 0
		} else {
			out.LineCount = strings.Count(text, "\n") + 1
		}
	}
	return out, nil
}

func canonicalizeAnyPath(raw string) (string, error) {
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

// DetectLanguage maps common file extensions to syntax highlighting identifiers.
func DetectLanguage(relPath string) string {
	base := strings.ToLower(filepath.Base(relPath))
	switch base {
	case "dockerfile":
		return "dockerfile"
	case "makefile":
		return "makefile"
	case "go.mod", "go.sum":
		return "gomod"
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".md", ".mdx":
		return "markdown"
	case ".css":
		return "css"
	case ".html", ".htm":
		return "html"
	case ".sql":
		return "sql"
	case ".sh", ".bash", ".zsh":
		return "bash"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".php", ".phtml":
		return "php"
	default:
		return "text"
	}
}

// DetectLanguageFromContent refines extension-based language detection using
// shebang lines or PHP open tags for extensionless scripts (e.g. Symfony `console`).
func DetectLanguageFromContent(relPath, content string) string {
	if lang := DetectLanguage(relPath); lang != "text" {
		return lang
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return "text"
	}
	lines := strings.SplitN(trimmed, "\n", 4)
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "#!") {
		lower := strings.ToLower(first)
		switch {
		case strings.Contains(lower, "php"):
			return "php"
		case strings.Contains(lower, "python"):
			return "python"
		case strings.Contains(lower, "node"), strings.Contains(lower, "deno"), strings.Contains(lower, "bun"):
			return "javascript"
		case strings.Contains(lower, "bash"), strings.Contains(lower, "zsh"), strings.HasSuffix(lower, "/sh"), strings.Contains(lower, " sh"):
			return "bash"
		}
	}
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "<?php") || l == "<?" {
			return "php"
		}
	}
	return "text"
}

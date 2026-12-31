package workspaceinfra

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspace/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

const (
	defaultMaxIndexFiles   = 5000
	maxReplaceFilesAllowed = 200
)

var (
	_ workspace.FileCRUDPort       = FSAdapter{}
	_ workspace.FileIndexPort      = FSAdapter{}
	_ workspace.AdvancedSearchPort = FSAdapter{}
)

// WriteFileChecked behaves like WriteFile, but when expectedHash is non-empty
// verifies that the existing file's content hash still matches expectedHash.
// If another writer (e.g. a bot or external editor) modified the file on disk,
// it returns *workspace.FileConflictError containing the current disk version.
func (f FSAdapter) WriteFileChecked(ctx context.Context, rootDir, relPath, content, expectedHash string) (workspace.FileContent, error) {
	expected := strings.TrimSpace(expectedHash)
	if expected != "" {
		current, err := f.ReadFile(ctx, rootDir, relPath)
		if err == nil && current.ContentHash != "" && current.ContentHash != expected {
			return workspace.FileContent{}, &workspace.FileConflictError{
				Current: current,
				Reason:  fmt.Sprintf("%s was modified on disk since you opened it", current.Path),
			}
		}
	}
	return f.WriteFile(ctx, rootDir, relPath, content)
}

func resolveContainedMutateTarget(ctx context.Context, rootDir, relPath string) (canonRoot, normalized, target string, err error) {
	if strings.TrimSpace(relPath) == "" {
		return "", "", "", fmt.Errorf("%w: path is required", workspace.ErrInvalidRequest)
	}
	canonRoot, err = worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	decision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
	})
	if decision.Kind != rules.PathAllowed || decision.Normalized == "" {
		return "", "", "", fmt.Errorf("%w: %s", workspace.ErrPathDenied, decision.Reason)
	}
	if decision.Normalized == ".git" || strings.HasPrefix(decision.Normalized, ".git/") {
		return "", "", "", fmt.Errorf("%w: refusing to mutate inside .git directory", workspace.ErrPathDenied)
	}
	target = filepath.Join(canonRoot, filepath.FromSlash(decision.Normalized))
	if err := checkResolvedParent(canonRoot, target); err != nil {
		return "", "", "", err
	}
	return canonRoot, decision.Normalized, target, nil
}

// checkResolvedParent refuses a target whose folder is, through a link, outside
// of canonRoot or in .git. Folders that do not exist yet are skipped.
func checkResolvedParent(canonRoot, target string) error {
	dir := filepath.Dir(target)
	resolved, err := canonicalizeAnyPath(dir)
	for errors.Is(err, os.ErrNotExist) && dir != canonRoot {
		dir = filepath.Dir(dir)
		resolved, err = canonicalizeAnyPath(dir)
	}
	if err != nil {
		return fmt.Errorf("resolve parent directory: %w", err)
	}
	rel, err := filepath.Rel(canonRoot, resolved)
	if err != nil {
		return fmt.Errorf("%w: %w", workspace.ErrPathDenied, err)
	}
	decision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: rel,
		ResolvedTarget:    resolved,
	})
	if decision.Kind != rules.PathAllowed {
		return fmt.Errorf("%w: %s", workspace.ErrPathDenied, decision.Reason)
	}
	return nil
}

// CreateEntry creates a new file or directory inside rootDir, failing with
// ErrAlreadyExists if the target already exists.
func (f FSAdapter) CreateEntry(ctx context.Context, rootDir, relPath string, isDir bool, content string) (workspace.TreeEntry, error) {
	if err := ctx.Err(); err != nil {
		return workspace.TreeEntry{}, err
	}
	canonRoot, norm, target, err := resolveContainedMutateTarget(ctx, rootDir, relPath)
	if err != nil {
		return workspace.TreeEntry{}, err
	}
	if _, statErr := os.Lstat(target); statErr == nil {
		return workspace.TreeEntry{}, fmt.Errorf("%w: %s", workspace.ErrAlreadyExists, norm)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return workspace.TreeEntry{}, fmt.Errorf("inspect %q: %w", norm, statErr)
	}

	parentDir := filepath.Dir(target)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return workspace.TreeEntry{}, fmt.Errorf("create parent directory: %w", err)
	}

	if isDir {
		if err := os.Mkdir(target, 0o755); err != nil {
			if errors.Is(err, os.ErrExist) {
				return workspace.TreeEntry{}, fmt.Errorf("%w: %s", workspace.ErrAlreadyExists, norm)
			}
			return workspace.TreeEntry{}, fmt.Errorf("create directory %q: %w", norm, err)
		}
		info, _ := os.Stat(target)
		modTime := info.ModTime().UTC()
		return workspace.TreeEntry{
			Name:    filepath.Base(norm),
			Path:    norm,
			Kind:    workspace.EntryDir,
			ModTime: modTime,
		}, nil
	}

	saved, err := f.WriteFile(ctx, canonRoot, norm, content)
	if err != nil {
		return workspace.TreeEntry{}, err
	}
	return workspace.TreeEntry{
		Name:      saved.Name,
		Path:      saved.Path,
		Kind:      workspace.EntryFile,
		SizeBytes: saved.SizeBytes,
		ModTime:   saved.ModTime,
	}, nil
}

// RenameEntry renames or moves a file or directory within rootDir.
func (f FSAdapter) RenameEntry(ctx context.Context, rootDir, oldRelPath, newRelPath string) (workspace.TreeEntry, error) {
	if err := ctx.Err(); err != nil {
		return workspace.TreeEntry{}, err
	}
	_, oldNorm, oldTarget, err := resolveContainedMutateTarget(ctx, rootDir, oldRelPath)
	if err != nil {
		return workspace.TreeEntry{}, err
	}
	_, newNorm, newTarget, err := resolveContainedMutateTarget(ctx, rootDir, newRelPath)
	if err != nil {
		return workspace.TreeEntry{}, err
	}
	if oldNorm == newNorm {
		return workspace.TreeEntry{}, fmt.Errorf("%w: source and destination paths are identical", workspace.ErrInvalidRequest)
	}
	srcInfo, err := os.Lstat(oldTarget)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workspace.TreeEntry{}, fmt.Errorf("%w: %s", workspace.ErrNotFound, oldNorm)
		}
		return workspace.TreeEntry{}, fmt.Errorf("stat %q: %w", oldNorm, err)
	}
	// On macOS and Windows readme.md and README.md are the same file.
	if dstInfo, statErr := os.Lstat(newTarget); statErr == nil && !(strings.EqualFold(oldNorm, newNorm) && os.SameFile(srcInfo, dstInfo)) {
		return workspace.TreeEntry{}, fmt.Errorf("%w: %s", workspace.ErrAlreadyExists, newNorm)
	}
	parentDir := filepath.Dir(newTarget)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return workspace.TreeEntry{}, fmt.Errorf("create destination parent: %w", err)
	}
	if err := os.Rename(oldTarget, newTarget); err != nil {
		return workspace.TreeEntry{}, fmt.Errorf("rename %q -> %q: %w", oldNorm, newNorm, err)
	}
	info, _ := os.Lstat(newTarget)
	kind := workspace.EntryFile
	if srcInfo.IsDir() {
		kind = workspace.EntryDir
	}
	entry := workspace.TreeEntry{
		Name: filepath.Base(newNorm),
		Path: newNorm,
		Kind: kind,
	}
	if info != nil {
		entry.SizeBytes = info.Size()
		entry.ModTime = info.ModTime().UTC()
	}
	return entry, nil
}

// DeleteEntry deletes a file or directory strictly inside rootDir.
func (f FSAdapter) DeleteEntry(ctx context.Context, rootDir, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, norm, target, err := resolveContainedMutateTarget(ctx, rootDir, relPath)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", workspace.ErrNotFound, norm)
		}
		return fmt.Errorf("stat %q: %w", norm, err)
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("delete %q: %w", norm, err)
	}
	return nil
}

// ListFileIndex returns a bounded sorted flat list of relative file paths for
// Quick Open (Cmd+P) fuzzy search, skipping .git and build/dependency folders.
func (f FSAdapter) ListFileIndex(ctx context.Context, rootDir string, maxFiles int) (workspace.FileIndexResponse, error) {
	if err := ctx.Err(); err != nil {
		return workspace.FileIndexResponse{}, err
	}
	if maxFiles <= 0 || maxFiles > 10000 {
		maxFiles = defaultMaxIndexFiles
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.FileIndexResponse{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}

	files := make([]string, 0, 256)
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
		rel, err := filepath.Rel(canonRoot, p)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		if len(files) >= maxFiles {
			truncated = true
			return filepath.SkipAll
		}
		return nil
	})
	sort.Strings(files)
	return workspace.FileIndexResponse{
		RootPath:  canonRoot,
		Files:     files,
		Truncated: truncated,
	}, nil
}

func compileSearchRegexp(query string, opts workspace.SearchOptions) (*regexp.Regexp, error) {
	pattern := query
	if !opts.Regex {
		pattern = regexp.QuoteMeta(query)
	}
	if opts.WholeWord {
		pattern = `\b(?:` + pattern + `)\b`
	}
	if !opts.CaseSensitive {
		pattern = `(?i)` + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid search pattern: %v", workspace.ErrInvalidRequest, err)
	}
	return re, nil
}

func matchesGlobList(relPath, rawGlobs string) bool {
	trimmed := strings.TrimSpace(rawGlobs)
	if trimmed == "" {
		return false
	}
	base := filepath.Base(relPath)
	for _, token := range strings.Split(trimmed, ",") {
		pat := strings.TrimSpace(token)
		if pat == "" {
			continue
		}
		if ok, _ := filepath.Match(pat, relPath); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, base); ok {
			return true
		}
		// Simple prefix/substring fallback for patterns like "src/**" or "*.test.ts".
		if strings.HasSuffix(pat, "/**") {
			prefix := strings.TrimSuffix(pat, "/**")
			if relPath == prefix || strings.HasPrefix(relPath, prefix+"/") {
				return true
			}
		}
		if strings.HasPrefix(pat, "**/") {
			suffix := strings.TrimPrefix(pat, "**/")
			if ok, _ := filepath.Match(suffix, base); ok {
				return true
			}
			if ok, _ := filepath.Match(suffix, relPath); ok {
				return true
			}
		}
	}
	return false
}

func shouldVisitSearchPath(relSlash string, opts workspace.SearchOptions) bool {
	if strings.TrimSpace(opts.IncludeGlob) != "" && !matchesGlobList(relSlash, opts.IncludeGlob) {
		return false
	}
	if strings.TrimSpace(opts.ExcludeGlob) != "" && matchesGlobList(relSlash, opts.ExcludeGlob) {
		return false
	}
	return true
}

// SearchFilesWithOptions searches across worktree files with case-sensitive,
// regex, whole-word, and include/exclude glob filtering.
func (f FSAdapter) SearchFilesWithOptions(ctx context.Context, rootDir, query string, opts workspace.SearchOptions) (workspace.SearchResponse, error) {
	if err := ctx.Err(); err != nil {
		return workspace.SearchResponse{}, err
	}
	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return workspace.SearchResponse{}, fmt.Errorf("%w: search query is required", workspace.ErrInvalidRequest)
	}
	maxMatches := opts.MaxMatches
	if maxMatches <= 0 || maxMatches > 300 {
		maxMatches = defaultMaxSearchMatches
	}
	re, err := compileSearchRegexp(cleanQuery, opts)
	if err != nil {
		return workspace.SearchResponse{}, err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.SearchResponse{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}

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
		rel, err := filepath.Rel(canonRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !shouldVisitSearchPath(relSlash, opts) {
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
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			loc := re.FindStringIndex(line)
			if loc == nil {
				continue
			}
			preview := strings.TrimSpace(line)
			if len(preview) > 220 {
				preview = preview[:220] + "…"
			}
			matches = append(matches, workspace.SearchMatch{
				Path:    relSlash,
				Line:    lineNo,
				Column:  loc[0] + 1,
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

// ReplaceInFiles replaces all matching occurrences across matching worktree
// files (or a specific list of relative paths) atomically via WriteFile.
func (f FSAdapter) ReplaceInFiles(ctx context.Context, rootDir, query, replacement string, opts workspace.SearchOptions, paths []string) (workspace.ReplaceResponse, error) {
	if err := ctx.Err(); err != nil {
		return workspace.ReplaceResponse{}, err
	}
	cleanQuery := strings.TrimSpace(query)
	if cleanQuery == "" {
		return workspace.ReplaceResponse{}, fmt.Errorf("%w: search query is required", workspace.ErrInvalidRequest)
	}
	re, err := compileSearchRegexp(cleanQuery, opts)
	if err != nil {
		return workspace.ReplaceResponse{}, err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.ReplaceResponse{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}

	var candidatePaths []string
	if len(paths) > 0 {
		seen := make(map[string]bool)
		for _, p := range paths {
			dec := rules.DecidePathContainment(rules.PathContainmentFacts{
				CanonicalRoot:     canonRoot,
				RequestedRelative: p,
			})
			if dec.Kind != rules.PathAllowed || dec.Normalized == "" || seen[dec.Normalized] {
				continue
			}
			seen[dec.Normalized] = true
			candidatePaths = append(candidatePaths, dec.Normalized)
		}
	} else {
		found, err := f.SearchFilesWithOptions(ctx, canonRoot, cleanQuery, workspace.SearchOptions{
			CaseSensitive: opts.CaseSensitive,
			Regex:         opts.Regex,
			WholeWord:     opts.WholeWord,
			IncludeGlob:   opts.IncludeGlob,
			ExcludeGlob:   opts.ExcludeGlob,
			MaxMatches:    300,
		})
		if err != nil {
			return workspace.ReplaceResponse{}, err
		}
		seen := make(map[string]bool)
		for _, m := range found.Matches {
			if !seen[m.Path] {
				seen[m.Path] = true
				candidatePaths = append(candidatePaths, m.Path)
			}
		}
	}

	if len(candidatePaths) > maxReplaceFilesAllowed {
		candidatePaths = candidatePaths[:maxReplaceFilesAllowed]
	}

	var res workspace.ReplaceResponse
	for _, rel := range candidatePaths {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		abs := filepath.Join(canonRoot, filepath.FromSlash(rel))
		info, err := os.Stat(abs)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSearchFileBytes {
			continue
		}
		data, err := os.ReadFile(abs)
		if err != nil || bytes.IndexByte(data[:min(len(data), 4096)], 0) >= 0 {
			continue
		}
		orig := string(data)
		updated, hits := replaceInLines(re, orig, replacement, opts.Regex)
		if updated == orig {
			continue
		}
		if _, err := f.WriteFile(ctx, canonRoot, rel, updated); err != nil {
			return res, err
		}
		res.FilesModified++
		res.Replacements += hits
		res.ModifiedPaths = append(res.ModifiedPaths, rel)
	}
	return res, nil
}

// replaceInLines replaces in each line on its own, because the search shows
// matches by line. Otherwise "foo\s*" would also delete the line break after it.
func replaceInLines(re *regexp.Regexp, text, replacement string, expand bool) (updated string, hits int) {
	var out strings.Builder
	for _, full := range strings.SplitAfter(text, "\n") {
		line := strings.TrimSuffix(strings.TrimSuffix(full, "\n"), "\r")
		if found := len(re.FindAllStringIndex(line, -1)); found > 0 {
			hits += found
			if expand {
				out.WriteString(re.ReplaceAllString(line, replacement))
			} else {
				out.WriteString(re.ReplaceAllLiteralString(line, replacement))
			}
		} else {
			out.WriteString(line)
		}
		out.WriteString(full[len(line):])
	}
	return out.String(), hits
}

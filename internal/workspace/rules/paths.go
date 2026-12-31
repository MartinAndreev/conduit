// Package rules owns pure deterministic policy decisions for workspace file
// browsing, containment validation, and bounded preview classification.
// It performs no I/O and depends only on standard library packages.
package rules

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultMaxPreviewBytes bounds file content returned to the Workbench UI.
	DefaultMaxPreviewBytes int64 = 512 * 1024
	// DefaultMaxDiffBytes bounds unified diff output returned for one file.
	DefaultMaxDiffBytes int64 = 512 * 1024
	// DefaultMaxTreeEntries bounds directory entries returned in one tree listing.
	DefaultMaxTreeEntries = 2000
	// DefaultTreeDepth bounds recursive directory listing depth.
	DefaultTreeDepth = 4
)

// PathContainmentKind classifies whether a requested relative path is contained
// safely within an allowed canonical root directory.
type PathContainmentKind string

const (
	PathAllowed        PathContainmentKind = "allowed"
	PathRootInvalid    PathContainmentKind = "root_invalid"
	PathTraversal      PathContainmentKind = "traversal"
	PathAbsoluteDenied PathContainmentKind = "absolute_denied"
	PathSymlinkEscape  PathContainmentKind = "symlink_escape"
	PathInternalDenied PathContainmentKind = "internal_denied"
)

// PathContainmentFacts supplies resolved path facts for containment validation.
type PathContainmentFacts struct {
	CanonicalRoot     string
	RequestedRelative string
	ResolvedTarget    string
	AllowInternalGit  bool
}

// PathContainmentDecision is the typed decision returned by DecidePathContainment.
type PathContainmentDecision struct {
	Kind       PathContainmentKind
	Reason     string
	Normalized string
}

// DecidePathContainment enforces that a requested relative path stays strictly
// inside CanonicalRoot without traversal segments, absolute overrides, `.git`
// internal metadata access, or symlink escapes.
func DecidePathContainment(facts PathContainmentFacts) PathContainmentDecision {
	root := filepath.Clean(strings.TrimSpace(facts.CanonicalRoot))
	if root == "" || root == "." || !filepath.IsAbs(root) {
		return PathContainmentDecision{
			Kind:   PathRootInvalid,
			Reason: "canonical root directory must be an absolute path",
		}
	}

	raw := strings.TrimSpace(facts.RequestedRelative)
	if raw == "" || raw == "." {
		if resolved := strings.TrimSpace(facts.ResolvedTarget); resolved != "" {
			if !isWithinRoot(root, filepath.Clean(resolved)) {
				return PathContainmentDecision{
					Kind:   PathSymlinkEscape,
					Reason: "resolved target escapes canonical worktree root",
				}
			}
		}
		return PathContainmentDecision{
			Kind:       PathAllowed,
			Reason:     "root directory requested",
			Normalized: "",
		}
	}

	if strings.ContainsRune(raw, '\x00') {
		return PathContainmentDecision{
			Kind:   PathTraversal,
			Reason: "path must not contain NUL bytes",
		}
	}

	slashRaw := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(slashRaw, "/") || filepath.IsAbs(raw) {
		return PathContainmentDecision{
			Kind:   PathAbsoluteDenied,
			Reason: "absolute paths are not permitted; pass a path relative to the worktree root",
		}
	}

	cleaned := filepath.ToSlash(filepath.Clean(slashRaw))
	if cleaned == "." {
		cleaned = ""
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains("/"+cleaned+"/", "/../") {
		return PathContainmentDecision{
			Kind:   PathTraversal,
			Reason: "path escapes worktree root via parent directory traversal",
		}
	}

	if !facts.AllowInternalGit && cleaned != "" {
		first := cleaned
		if idx := strings.IndexByte(cleaned, '/'); idx >= 0 {
			first = cleaned[:idx]
		}
		// The file systems of macOS and Windows open .git by .GIT too.
		if strings.EqualFold(first, ".git") {
			return PathContainmentDecision{
				Kind:   PathInternalDenied,
				Reason: "direct access to .git internal metadata is denied",
			}
		}
	}

	if resolved := strings.TrimSpace(facts.ResolvedTarget); resolved != "" {
		if !isWithinRoot(root, filepath.Clean(resolved)) {
			return PathContainmentDecision{
				Kind:   PathSymlinkEscape,
				Reason: "resolved target path escapes canonical worktree root",
			}
		}
	}

	return PathContainmentDecision{
		Kind:       PathAllowed,
		Reason:     "path is contained within worktree root",
		Normalized: cleaned,
	}
}

func isWithinRoot(canonicalRoot, resolvedTarget string) bool {
	if resolvedTarget == canonicalRoot {
		return true
	}
	rel, err := filepath.Rel(canonicalRoot, resolvedTarget)
	if err != nil {
		return false
	}
	slashRel := filepath.ToSlash(rel)
	return slashRel != ".." && !strings.HasPrefix(slashRel, "../")
}

// FilePreviewKind classifies how a file may be rendered in the Workbench viewer.
type FilePreviewKind string

const (
	PreviewText     FilePreviewKind = "text"
	PreviewBinary   FilePreviewKind = "binary"
	PreviewTooLarge FilePreviewKind = "too_large"
	PreviewNotFile  FilePreviewKind = "not_file"
)

// FilePreviewFacts supplies bounded observation facts about a target file.
type FilePreviewFacts struct {
	IsRegular bool
	SizeBytes int64
	MaxBytes  int64
	Sample    []byte
}

// FilePreviewDecision is the typed decision returned by DecideFilePreview.
type FilePreviewDecision struct {
	Kind   FilePreviewKind
	Reason string
}

// DecideFilePreview classifies whether a file is safe to render as UTF-8 text,
// binary placeholder, or too-large placeholder without reading unbounded bytes.
func DecideFilePreview(facts FilePreviewFacts) FilePreviewDecision {
	if !facts.IsRegular {
		return FilePreviewDecision{
			Kind:   PreviewNotFile,
			Reason: "target is not a regular file",
		}
	}
	maxBytes := facts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxPreviewBytes
	}
	if facts.SizeBytes > maxBytes {
		return FilePreviewDecision{
			Kind:   PreviewTooLarge,
			Reason: "file exceeds bounded preview byte limit",
		}
	}
	if looksBinary(facts.Sample) {
		return FilePreviewDecision{
			Kind:   PreviewBinary,
			Reason: "file appears to contain binary data",
		}
	}
	return FilePreviewDecision{
		Kind:   PreviewText,
		Reason: "file is eligible for UTF-8 text preview",
	}
}

func looksBinary(sample []byte) bool {
	if len(sample) == 0 {
		return false
	}
	n := len(sample)
	if n > 8192 {
		n = 8192
	}
	chunk := sample[:n]
	for _, b := range chunk {
		if b == 0 {
			return true
		}
	}
	// If the full sample is small enough to be the whole file, check strict UTF-8.
	if len(sample) <= 8192 && !utf8.Valid(chunk) {
		return true
	}
	return false
}

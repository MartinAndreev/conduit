// Package workspace owns domain types, sentinel errors, and consumer-side ports
// for inspecting worktree file trees, bounded file previews, and live Git diffs.
// It performs no filesystem or process I/O.
package workspace

import (
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/workspace/rules"
)

const (
	DefaultMaxPreviewBytes = rules.DefaultMaxPreviewBytes
	DefaultMaxDiffBytes    = rules.DefaultMaxDiffBytes
	DefaultMaxTreeEntries  = rules.DefaultMaxTreeEntries
	DefaultTreeDepth       = rules.DefaultTreeDepth
)

var (
	ErrInvalidRequest = errors.New("workspace: invalid request")
	ErrNotFound       = errors.New("workspace: target not found")
	ErrAlreadyExists  = errors.New("workspace: target already exists")
	ErrConflict       = errors.New("workspace: file changed on disk")
	ErrPathDenied     = errors.New("workspace: path is outside allowed worktree root")
	ErrNotGitRepo     = errors.New("workspace: directory is not a git repository")
)

// FileConflictError wraps ErrConflict with the latest on-disk FileContent so
// the editor can offer Reload or Overwrite instead of silently clobbering edits.
type FileConflictError struct {
	Current FileContent
	Reason  string
}

func (e *FileConflictError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return ErrConflict.Error()
}

func (e *FileConflictError) Unwrap() error { return ErrConflict }

// EntryKind distinguishes files and directories in a file tree response.
type EntryKind string

const (
	EntryFile EntryKind = "file"
	EntryDir  EntryKind = "dir"
)

// TreeEntry represents one node in a worktree file tree listing.
type TreeEntry struct {
	Name        string       `json:"name"`
	Path        string       `json:"path"`
	Kind        EntryKind    `json:"kind"`
	SizeBytes   int64        `json:"size_bytes,omitempty"`
	ModTime     time.Time    `json:"mod_time,omitempty"`
	HasChildren bool         `json:"has_children,omitempty"`
	Children    []*TreeEntry `json:"children,omitempty"`
}

// FileTreeResponse is the bounded directory tree rooted at RootPath.
type FileTreeResponse struct {
	RootPath   string       `json:"root_path"`
	WorktreeID string       `json:"worktree_id,omitempty"`
	BasePath   string       `json:"base_path,omitempty"`
	Entries    []*TreeEntry `json:"entries"`
	Truncated  bool         `json:"truncated,omitempty"`
}

// FileContent represents a bounded file preview returned to the Workbench UI.
type FileContent struct {
	Path        string                `json:"path"`
	Name        string                `json:"name"`
	Language    string                `json:"language"`
	Preview     rules.FilePreviewKind `json:"preview"`
	SizeBytes   int64                 `json:"size_bytes"`
	LineCount   int                   `json:"line_count"`
	ModTime     time.Time             `json:"mod_time"`
	ContentHash string                `json:"content_hash,omitempty"`
	Content     string                `json:"content,omitempty"`
	Reason      string                `json:"reason,omitempty"`
}

// FileIndexResponse returns a bounded flat list of relative file paths for
// instant Quick Open (Cmd+P) fuzzy search.
type FileIndexResponse struct {
	RootPath   string   `json:"root_path"`
	WorktreeID string   `json:"worktree_id,omitempty"`
	Files      []string `json:"files"`
	Truncated  bool     `json:"truncated,omitempty"`
}

// ChangeStatus is a normalized single-letter Git status indicator.
type ChangeStatus string

const (
	StatusModified  ChangeStatus = "M"
	StatusAdded     ChangeStatus = "A"
	StatusDeleted   ChangeStatus = "D"
	StatusRenamed   ChangeStatus = "R"
	StatusUntracked ChangeStatus = "?"
	StatusConflict  ChangeStatus = "U"
)

// ChangeEntry describes one modified, staged, or untracked file in a worktree.
type ChangeEntry struct {
	Path         string       `json:"path"`
	OriginalPath string       `json:"original_path,omitempty"`
	Status       ChangeStatus `json:"status"`
	Staged       bool         `json:"staged"`
	Unstaged     bool         `json:"unstaged"`
	Additions    int          `json:"additions"`
	Deletions    int          `json:"deletions"`
	Binary       bool         `json:"binary,omitempty"`
}

// ChangesSummary summarizes live Git changes in one worktree.
type ChangesSummary struct {
	WorktreeID     string        `json:"worktree_id,omitempty"`
	RootPath       string        `json:"root_path"`
	Branch         string        `json:"branch,omitempty"`
	HeadCommitSHA  string        `json:"head_commit_sha,omitempty"`
	IsGitRepo      bool          `json:"is_git_repo"`
	TotalAdditions int           `json:"total_additions"`
	TotalDeletions int           `json:"total_deletions"`
	Changes        []ChangeEntry `json:"changes"`
}

// DiffLineKind categorizes one line inside a parsed diff hunk.
type DiffLineKind string

const (
	DiffContext DiffLineKind = "context"
	DiffAdd     DiffLineKind = "add"
	DiffDelete  DiffLineKind = "delete"
	DiffMeta    DiffLineKind = "meta"
)

// DiffLine is one line in a parsed unified diff hunk.
type DiffLine struct {
	Kind    DiffLineKind `json:"kind"`
	OldLine int          `json:"old_line,omitempty"`
	NewLine int          `json:"new_line,omitempty"`
	Content string       `json:"content"`
}

// DiffHunk is one contiguous diff hunk with header and structured lines.
type DiffHunk struct {
	Header   string     `json:"header"`
	OldStart int        `json:"old_start"`
	OldCount int        `json:"old_count"`
	NewStart int        `json:"new_start"`
	NewCount int        `json:"new_count"`
	Lines    []DiffLine `json:"lines"`
}

// FileDiff returns both raw unified diff text and parsed hunks for inline or
// side-by-side rendering in the Workbench UI.
type FileDiff struct {
	Path      string       `json:"path"`
	Status    ChangeStatus `json:"status"`
	Language  string       `json:"language"`
	Additions int          `json:"additions"`
	Deletions int          `json:"deletions"`
	Binary    bool         `json:"binary,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
	Unified   string       `json:"unified"`
	Hunks     []DiffHunk   `json:"hunks"`
}

// GitCommitResult captures the resulting commit SHA and summary after `git commit`.
type GitCommitResult struct {
	CommitSHA string `json:"commit_sha"`
	Branch    string `json:"branch,omitempty"`
	Summary   string `json:"summary"`
}

// GitPushResult captures the remote and branch pushed after `git push`.
type GitPushResult struct {
	Remote string `json:"remote"`
	Branch string `json:"branch"`
	Output string `json:"output,omitempty"`
}

// SearchMatch represents one line match inside a worktree text search.
type SearchMatch struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Preview string `json:"preview"`
}

// SearchOptions configures worktree-wide search and replace.
type SearchOptions struct {
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
	Regex         bool   `json:"regex,omitempty"`
	WholeWord     bool   `json:"whole_word,omitempty"`
	IncludeGlob   string `json:"include_glob,omitempty"`
	ExcludeGlob   string `json:"exclude_glob,omitempty"`
	MaxMatches    int    `json:"limit,omitempty"`
}

// SearchResponse holds bounded worktree text search matches.
type SearchResponse struct {
	Query     string        `json:"query"`
	RootPath  string        `json:"root_path"`
	Matches   []SearchMatch `json:"matches"`
	Truncated bool          `json:"truncated,omitempty"`
}

// ReplaceResponse reports how many files and occurrences were updated by a
// worktree-wide replace operation.
type ReplaceResponse struct {
	FilesModified int      `json:"files_modified"`
	Replacements  int      `json:"replacements"`
	ModifiedPaths []string `json:"modified_paths"`
}

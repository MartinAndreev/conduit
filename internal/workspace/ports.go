package workspace

import "context"

// FilesystemPort provides bounded, containment-checked tree and file reads.
type FilesystemPort interface {
	ListTree(ctx context.Context, rootDir, relPath string, maxDepth int) (FileTreeResponse, error)
	ReadFile(ctx context.Context, rootDir, relPath string) (FileContent, error)
}

// FileWriterPort persists atomic containment-checked file edits inside a worktree.
type FileWriterPort interface {
	WriteFile(ctx context.Context, rootDir, relPath, content string) (FileContent, error)
}

// FileCRUDPort extends FileWriterPort with optimistic hash-checked writes plus
// containment-checked create, rename/move, and delete operations.
type FileCRUDPort interface {
	WriteFileChecked(ctx context.Context, rootDir, relPath, content, expectedHash string) (FileContent, error)
	CreateEntry(ctx context.Context, rootDir, relPath string, isDir bool, content string) (TreeEntry, error)
	RenameEntry(ctx context.Context, rootDir, oldRelPath, newRelPath string) (TreeEntry, error)
	DeleteEntry(ctx context.Context, rootDir, relPath string) error
}

// FileIndexPort lists a bounded flat index of relative file paths for Quick Open.
type FileIndexPort interface {
	ListFileIndex(ctx context.Context, rootDir string, maxFiles int) (FileIndexResponse, error)
}

// FileSearchPort searches text across non-binary files inside a worktree.
type FileSearchPort interface {
	SearchFiles(ctx context.Context, rootDir, query string, maxMatches int) (SearchResponse, error)
}

// AdvancedSearchPort supports case-sensitive, regex, whole-word, glob-filtered
// worktree search and multi-file replace.
type AdvancedSearchPort interface {
	SearchFilesWithOptions(ctx context.Context, rootDir, query string, opts SearchOptions) (SearchResponse, error)
	ReplaceInFiles(ctx context.Context, rootDir, query, replacement string, opts SearchOptions, paths []string) (ReplaceResponse, error)
}

// GitDiffPort reads live Git status and file diffs for a canonical worktree root.
type GitDiffPort interface {
	ListChanges(ctx context.Context, rootDir string) (ChangesSummary, error)
	ReadFileDiff(ctx context.Context, rootDir, relPath string) (FileDiff, error)
}

// GitWritePort executes explicit human-initiated Git staging, commit, and push
// operations strictly inside a canonical worktree root.
type GitWritePort interface {
	Stage(ctx context.Context, rootDir string, paths []string, all bool) error
	Unstage(ctx context.Context, rootDir string, paths []string, all bool) error
	Commit(ctx context.Context, rootDir, message string) (GitCommitResult, error)
	Push(ctx context.Context, rootDir, remote string, setUpstream bool) (GitPushResult, error)
}

// GitDiscardPort reverts unstaged modifications or removes untracked files in a worktree.
type GitDiscardPort interface {
	Discard(ctx context.Context, rootDir string, paths []string, all bool) error
}

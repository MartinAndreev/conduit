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

// FileSearchPort searches text across non-binary files inside a worktree.
type FileSearchPort interface {
	SearchFiles(ctx context.Context, rootDir, query string, maxMatches int) (SearchResponse, error)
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

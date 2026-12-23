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

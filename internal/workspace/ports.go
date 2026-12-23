package workspace

import "context"

// FilesystemPort provides bounded, containment-checked tree and file reads.
type FilesystemPort interface {
	ListTree(ctx context.Context, rootDir, relPath string, maxDepth int) (FileTreeResponse, error)
	ReadFile(ctx context.Context, rootDir, relPath string) (FileContent, error)
}

// GitDiffPort reads live Git status and file diffs for a canonical worktree root.
type GitDiffPort interface {
	ListChanges(ctx context.Context, rootDir string) (ChangesSummary, error)
	ReadFileDiff(ctx context.Context, rootDir, relPath string) (FileDiff, error)
}

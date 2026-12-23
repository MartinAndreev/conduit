package threads

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// Store persists first-class threads and 1:1 worktree metadata in Turso (v7).
type Store interface {
	CreateThread(ctx context.Context, thread Thread) (Thread, error)
	GetThread(ctx context.Context, projectID, threadID string) (Thread, error)
	FindThreadByTask(ctx context.Context, projectID string, kind LinkedTaskKind, taskID string) (Thread, bool, error)
	ListThreads(ctx context.Context, filter ThreadFilter) ([]Thread, error)
	UpdateThread(ctx context.Context, thread Thread, expectedVersion int64) (Thread, error)

	UpsertWorktreeMetadata(ctx context.Context, meta WorktreeMetadata) (WorktreeMetadata, error)
	GetWorktreeMetadata(ctx context.Context, projectID, worktreeID string) (WorktreeMetadata, bool, error)
	ListWorktreeMetadata(ctx context.Context, projectID string) ([]WorktreeMetadata, error)
	DeleteWorktreeMetadata(ctx context.Context, projectID, worktreeID string) error
}

// RepoInfo reports canonical Git repository metadata.
type RepoInfo struct {
	CanonicalRoot string
	DefaultBranch string
	HeadCommitSHA string
}

// CreateWorktreeSpec describes one Git worktree creation operation.
type CreateWorktreeSpec struct {
	RepoRoot   string
	TargetPath string
	BranchName string
	StartPoint string
}

// GitWorktreeObservation is a live filesystem + Git snapshot of one worktree.
type GitWorktreeObservation struct {
	DirectoryExists          bool
	ResolvedCanonicalPath    string
	IsValidGitWorktree       bool
	GitToplevelCanonicalPath string
	BranchName               string
	HeadCommitSHA            string
	Dirty                    bool
	UnpushedCommits          int
	HasUpstream              bool
}

// GitWorktreeListEntry is one entry reported by `git worktree list --porcelain`.
type GitWorktreeListEntry struct {
	CanonicalPath string
	HeadCommitSHA string
	BranchName    string
	Bare          bool
	Prunable      bool
}

// GitMergeResult describes the outcome of merging a child branch into an
// integration worktree. On Conflict == true, the integration worktree has been
// cleanly aborted back to its pre-merge state so neither branch loses data.
type GitMergeResult struct {
	Merged        bool
	Conflict      bool
	NewHeadSHA    string
	ConflictFiles []string
	Message       string
}

// GitWorktreePort abstracts Git CLI + canonical filesystem operations.
type GitWorktreePort interface {
	CanonicalizeExistingPath(ctx context.Context, path string) (string, error)
	CanonicalizeTargetPath(ctx context.Context, path string) (string, error)
	InspectRepo(ctx context.Context, repoPath string) (RepoInfo, error)
	CreateWorktree(ctx context.Context, spec CreateWorktreeSpec) (GitWorktreeObservation, error)
	InspectWorktree(ctx context.Context, repoPath, worktreePath string) (GitWorktreeObservation, error)
	ListWorktrees(ctx context.Context, repoPath string) ([]GitWorktreeListEntry, error)
	CommitsAhead(ctx context.Context, repoOrWorktreePath, baseRef, headRef string) (int, error)
	MergeBranch(ctx context.Context, integrationPath, childBranch, commitMessage string) (GitMergeResult, error)
	RemoveWorktree(ctx context.Context, repoPath, worktreePath string, force bool) error
	DeleteBranch(ctx context.Context, repoPath, branchName string, force bool) error
	PruneWorktrees(ctx context.Context, repoPath string) error
}

// WorktreeCachePort is satisfied by projectstate.WorktreeCacheStore.
type WorktreeCachePort = projectstate.WorktreeCacheStore

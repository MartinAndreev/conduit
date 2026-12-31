package threads

import (
	"context"
	"errors"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	domain "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
)

var (
	_ appchat.WorktreeAllocatorPort = (*Service)(nil)
	_ appexec.WorktreeFencer        = (*Service)(nil)
)

// AllocateForBotTurn adapts Service.AllocateWorktreeForBot to
// chat.WorktreeAllocatorPort. If the thread does not yet have a first-class
// threads row (legacy/ad-hoc chat threads), it returns allocated=false so chat
// falls back gracefully to the project's repository workspace.
func (s *Service) AllocateForBotTurn(
	ctx context.Context,
	projectID, threadID, botID string,
	role domainmcp.Role,
	writable bool,
	parallelWriterCount int,
	repoOverride string,
) (appchat.WorktreeTurnLease, bool, error) {
	lease, err := s.AllocateWorktreeForBot(ctx, AllocateWorktreeRequest{
		ProjectID:           projectID,
		ThreadID:            threadID,
		BotID:               botID,
		BotRole:             role,
		WorkspaceWritable:   writable,
		ParallelWriterCount: parallelWriterCount,
		RepoRootOverride:    repoOverride,
	})
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return appchat.WorktreeTurnLease{}, false, nil
		}
		return appchat.WorktreeTurnLease{}, false, err
	}
	return appchat.WorktreeTurnLease{
		InPlace:      lease.Decision.Kind == rules.AllocationProjectFolderWriter,
		WorktreeID:   lease.WorktreeID,
		WorkspaceDir: lease.CanonicalPath,
		BranchName:   lease.BranchName,
		Role:         string(lease.Role),
		Dirty:        lease.Dirty,
		BaseCommit:   lease.HeadCommitSHA,
		Release:      lease.Release,
	}, true, nil
}

// FenceWorktreeForRun adapts Service.FenceWorktree to execution.WorktreeFencer.
func (s *Service) FenceWorktreeForRun(ctx context.Context, projectID, threadID, worktreeID string) (string, string, error) {
	_, wt, err := s.FenceWorktree(ctx, FenceWorktreeRequest{
		ProjectID:  projectID,
		ThreadID:   threadID,
		WorktreeID: worktreeID,
	})
	if err != nil {
		return "", "", err
	}
	return wt.CanonicalPath, wt.HeadCommitSHA, nil
}

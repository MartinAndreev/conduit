// Package queries owns read-only, side-effect-free CQRS query handlers for
// Conduit's Workbench UI (files, git changes/diffs, todos/handovers, project
// memory, notes, pull requests/verifications/links, and harness quota).
package queries

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

// ProjectRootResolver resolves a registered project ID to its canonical path.
type ProjectRootResolver interface {
	ProjectCanonicalPath(ctx context.Context, projectID string) (string, bool, error)
}

// WorktreeRootResolver resolves a validated (projectID, optional worktreeID)
// pair into the canonical directory on disk without mutating state.
type WorktreeRootResolver struct {
	Projects      ProjectRootResolver
	WorktreeCache projectstate.WorktreeCacheStore
}

func (r WorktreeRootResolver) Resolve(ctx context.Context, projectID, worktreeID string) (string, error) {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return "", fmt.Errorf("%w: project_id is required", domain.ErrInvalidRequest)
	}
	if wtID := strings.TrimSpace(worktreeID); wtID != "" {
		return r.resolveWorktree(ctx, pid, wtID)
	}
	return r.resolveProject(ctx, pid)
}

func (r WorktreeRootResolver) resolveWorktree(ctx context.Context, projectID, worktreeID string) (string, error) {
	if r.WorktreeCache == nil {
		return "", fmt.Errorf("%w: worktree store unavailable", domain.ErrNotFound)
	}
	wt, err := r.WorktreeCache.GetWorktree(ctx, projectID, worktreeID)
	if errors.Is(err, projectstate.ErrNotFound) {
		return "", fmt.Errorf("%w: worktree %s", domain.ErrNotFound, worktreeID)
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(wt.CanonicalPath) == "" {
		return "", fmt.Errorf("%w: worktree %s has no canonical path", domain.ErrNotFound, worktreeID)
	}
	return wt.CanonicalPath, nil
}

func (r WorktreeRootResolver) resolveProject(ctx context.Context, projectID string) (string, error) {
	if r.Projects == nil {
		return "", fmt.Errorf("%w: project resolver unavailable", domain.ErrNotFound)
	}
	root, ok, err := r.Projects.ProjectCanonicalPath(ctx, projectID)
	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: project %s", domain.ErrNotFound, projectID)
	}
	return root, nil
}

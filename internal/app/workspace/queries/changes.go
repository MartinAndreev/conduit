package queries

import (
	"context"
	"errors"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

// ListChangesQuery requests live Git changes for a project or worktree.
type ListChangesQuery struct {
	ProjectID  string
	WorktreeID string
}

// ReadFileDiffQuery requests the structured live diff for one file.
type ReadFileDiffQuery struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
}

// ChangesHandler serves read-only live Git status and diff queries.
type ChangesHandler struct {
	Roots WorktreeRootResolver
	Git   domain.GitDiffPort
}

func (h ChangesHandler) ListChanges(ctx context.Context, q ListChangesQuery) (domain.ChangesSummary, error) {
	if h.Git == nil {
		return domain.ChangesSummary{}, errors.New("workspace git diff adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.ChangesSummary{}, err
	}
	summary, err := h.Git.ListChanges(ctx, root)
	if err != nil {
		return domain.ChangesSummary{}, err
	}
	summary.WorktreeID = strings.TrimSpace(q.WorktreeID)
	return summary, nil
}

func (h ChangesHandler) ReadFileDiff(ctx context.Context, q ReadFileDiffQuery) (domain.FileDiff, error) {
	if h.Git == nil {
		return domain.FileDiff{}, errors.New("workspace git diff adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.FileDiff{}, err
	}
	return h.Git.ReadFileDiff(ctx, root, q.RelPath)
}

package commands

import (
	"context"
	"errors"
	"strings"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

type GitStageCommand struct {
	ProjectID  string
	WorktreeID string
	Paths      []string
	All        bool
}

type GitCommitCommand struct {
	ProjectID  string
	WorktreeID string
	Message    string
}

type GitPushCommand struct {
	ProjectID   string
	WorktreeID  string
	Remote      string
	SetUpstream bool
}

// GitHandler serves explicit human-initiated Git staging, commit, and push commands.
type GitHandler struct {
	Roots       queries.WorktreeRootResolver
	Git         domain.GitWritePort
	PublishLive func(kind string, payload any)
}

func (h GitHandler) Stage(ctx context.Context, cmd GitStageCommand) error {
	if h.Git == nil {
		return errors.New("git write adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return err
	}
	if err := h.Git.Stage(ctx, root, cmd.Paths, cmd.All); err != nil {
		return err
	}
	h.emit(cmd.ProjectID, cmd.WorktreeID, "staged")
	return nil
}

func (h GitHandler) Unstage(ctx context.Context, cmd GitStageCommand) error {
	if h.Git == nil {
		return errors.New("git write adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return err
	}
	if err := h.Git.Unstage(ctx, root, cmd.Paths, cmd.All); err != nil {
		return err
	}
	h.emit(cmd.ProjectID, cmd.WorktreeID, "unstaged")
	return nil
}

func (h GitHandler) Commit(ctx context.Context, cmd GitCommitCommand) (domain.GitCommitResult, error) {
	if h.Git == nil {
		return domain.GitCommitResult{}, errors.New("git write adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.GitCommitResult{}, err
	}
	res, err := h.Git.Commit(ctx, root, cmd.Message)
	if err != nil {
		return domain.GitCommitResult{}, err
	}
	h.emit(cmd.ProjectID, cmd.WorktreeID, "committed")
	return res, nil
}

func (h GitHandler) Push(ctx context.Context, cmd GitPushCommand) (domain.GitPushResult, error) {
	if h.Git == nil {
		return domain.GitPushResult{}, errors.New("git write adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.GitPushResult{}, err
	}
	res, err := h.Git.Push(ctx, root, cmd.Remote, cmd.SetUpstream)
	if err != nil {
		return domain.GitPushResult{}, err
	}
	h.emit(cmd.ProjectID, cmd.WorktreeID, "pushed")
	return res, nil
}

func (h GitHandler) Discard(ctx context.Context, cmd GitStageCommand) error {
	discarder, ok := h.Git.(domain.GitDiscardPort)
	if !ok || discarder == nil {
		return errors.New("git discard adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return err
	}
	if err := discarder.Discard(ctx, root, cmd.Paths, cmd.All); err != nil {
		return err
	}
	h.emit(cmd.ProjectID, cmd.WorktreeID, "discarded")
	return nil
}

func (h GitHandler) emit(projectID, worktreeID, action string) {
	if h.PublishLive != nil {
		h.PublishLive("workbench.git_updated", map[string]any{
			"project_id":  strings.TrimSpace(projectID),
			"worktree_id": strings.TrimSpace(worktreeID),
			"action":      action,
		})
	}
}

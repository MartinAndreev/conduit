package commands

import (
	"context"
	"errors"
	"strings"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

// SaveFileCommand persists a worktree-contained file edit.
type SaveFileCommand struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
	Content    string
}

// FilesHandler serves mutating file write commands in the active worktree.
type FilesHandler struct {
	Roots       queries.WorktreeRootResolver
	Writer      domain.FileWriterPort
	PublishLive func(kind string, payload any)
}

func (h FilesHandler) SaveFile(ctx context.Context, cmd SaveFileCommand) (domain.FileContent, error) {
	if h.Writer == nil {
		return domain.FileContent{}, errors.New("workspace file writer adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.FileContent{}, err
	}
	saved, err := h.Writer.WriteFile(ctx, root, cmd.RelPath, cmd.Content)
	if err != nil {
		return domain.FileContent{}, err
	}
	if h.PublishLive != nil {
		h.PublishLive("workbench.file_saved", map[string]any{
			"project_id":  strings.TrimSpace(cmd.ProjectID),
			"worktree_id": strings.TrimSpace(cmd.WorktreeID),
			"path":        saved.Path,
			"size_bytes":  saved.SizeBytes,
		})
	}
	return saved, nil
}

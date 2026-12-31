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
	ProjectID    string
	WorktreeID   string
	RelPath      string
	Content      string
	ExpectedHash string
}

// CreateEntryCommand creates a new file or directory inside the active worktree.
type CreateEntryCommand struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
	IsDir      bool
	Content    string
}

// RenameEntryCommand renames or moves a file or directory inside the active worktree.
type RenameEntryCommand struct {
	ProjectID  string
	WorktreeID string
	OldRelPath string
	NewRelPath string
}

// DeleteEntryCommand deletes a file or directory inside the active worktree.
type DeleteEntryCommand struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
}

// ReplaceInFilesCommand performs a worktree-wide search & replace.
type ReplaceInFilesCommand struct {
	ProjectID   string
	WorktreeID  string
	Query       string
	Replacement string
	Options     domain.SearchOptions
	Paths       []string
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
	var saved domain.FileContent
	if strings.TrimSpace(cmd.ExpectedHash) != "" {
		if crud, ok := h.Writer.(domain.FileCRUDPort); ok {
			saved, err = crud.WriteFileChecked(ctx, root, cmd.RelPath, cmd.Content, cmd.ExpectedHash)
		} else {
			saved, err = h.Writer.WriteFile(ctx, root, cmd.RelPath, cmd.Content)
		}
	} else {
		saved, err = h.Writer.WriteFile(ctx, root, cmd.RelPath, cmd.Content)
	}
	if err != nil {
		return domain.FileContent{}, err
	}
	if h.PublishLive != nil {
		h.PublishLive("workbench.file_saved", map[string]any{
			"project_id":   strings.TrimSpace(cmd.ProjectID),
			"worktree_id":  strings.TrimSpace(cmd.WorktreeID),
			"path":         saved.Path,
			"size_bytes":   saved.SizeBytes,
			"content_hash": saved.ContentHash,
		})
	}
	return saved, nil
}

func (h FilesHandler) CreateEntry(ctx context.Context, cmd CreateEntryCommand) (domain.TreeEntry, error) {
	crud, ok := h.Writer.(domain.FileCRUDPort)
	if !ok || crud == nil {
		return domain.TreeEntry{}, errors.New("workspace file CRUD adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.TreeEntry{}, err
	}
	entry, err := crud.CreateEntry(ctx, root, cmd.RelPath, cmd.IsDir, cmd.Content)
	if err != nil {
		return domain.TreeEntry{}, err
	}
	h.emitFilesChanged(cmd.ProjectID, cmd.WorktreeID, "created", entry.Path)
	return entry, nil
}

func (h FilesHandler) RenameEntry(ctx context.Context, cmd RenameEntryCommand) (domain.TreeEntry, error) {
	crud, ok := h.Writer.(domain.FileCRUDPort)
	if !ok || crud == nil {
		return domain.TreeEntry{}, errors.New("workspace file CRUD adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.TreeEntry{}, err
	}
	entry, err := crud.RenameEntry(ctx, root, cmd.OldRelPath, cmd.NewRelPath)
	if err != nil {
		return domain.TreeEntry{}, err
	}
	h.emitFilesChanged(cmd.ProjectID, cmd.WorktreeID, "renamed", entry.Path)
	return entry, nil
}

func (h FilesHandler) DeleteEntry(ctx context.Context, cmd DeleteEntryCommand) error {
	crud, ok := h.Writer.(domain.FileCRUDPort)
	if !ok || crud == nil {
		return errors.New("workspace file CRUD adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return err
	}
	if err := crud.DeleteEntry(ctx, root, cmd.RelPath); err != nil {
		return err
	}
	h.emitFilesChanged(cmd.ProjectID, cmd.WorktreeID, "deleted", cmd.RelPath)
	return nil
}

func (h FilesHandler) ReplaceInFiles(ctx context.Context, cmd ReplaceInFilesCommand) (domain.ReplaceResponse, error) {
	adv, ok := h.Writer.(domain.AdvancedSearchPort)
	if !ok || adv == nil {
		return domain.ReplaceResponse{}, errors.New("workspace replace adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, cmd.ProjectID, cmd.WorktreeID)
	if err != nil {
		return domain.ReplaceResponse{}, err
	}
	res, err := adv.ReplaceInFiles(ctx, root, cmd.Query, cmd.Replacement, cmd.Options, cmd.Paths)
	if err != nil {
		return domain.ReplaceResponse{}, err
	}
	if res.FilesModified > 0 {
		h.emitFilesChanged(cmd.ProjectID, cmd.WorktreeID, "replaced", "")
	}
	return res, nil
}

func (h FilesHandler) emitFilesChanged(projectID, worktreeID, action, path string) {
	if h.PublishLive != nil {
		h.PublishLive("workbench.files_changed", map[string]any{
			"project_id":  strings.TrimSpace(projectID),
			"worktree_id": strings.TrimSpace(worktreeID),
			"action":      action,
			"path":        path,
		})
	}
}

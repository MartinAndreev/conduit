package queries

import (
	"context"
	"errors"
	"strings"

	domain "github.com/MartinAndreev/conduit/internal/workspace"
)

// ListFilesQuery describes a read-only worktree directory tree query.
type ListFilesQuery struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
	Depth      int
}

// ReadFileQuery describes a bounded file preview query.
type ReadFileQuery struct {
	ProjectID  string
	WorktreeID string
	RelPath    string
}

// FilesHandler serves read-only file tree and file preview queries.
type FilesHandler struct {
	Roots WorktreeRootResolver
	FS    domain.FilesystemPort
}

func (h FilesHandler) ListFiles(ctx context.Context, q ListFilesQuery) (domain.FileTreeResponse, error) {
	if h.FS == nil {
		return domain.FileTreeResponse{}, errors.New("workspace filesystem adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.FileTreeResponse{}, err
	}
	resp, err := h.FS.ListTree(ctx, root, q.RelPath, q.Depth)
	if err != nil {
		return domain.FileTreeResponse{}, err
	}
	resp.WorktreeID = strings.TrimSpace(q.WorktreeID)
	return resp, nil
}

func (h FilesHandler) ReadFile(ctx context.Context, q ReadFileQuery) (domain.FileContent, error) {
	if h.FS == nil {
		return domain.FileContent{}, errors.New("workspace filesystem adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.FileContent{}, err
	}
	return h.FS.ReadFile(ctx, root, q.RelPath)
}

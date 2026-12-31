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

// SearchFilesQuery describes a bounded worktree text search query.
type SearchFilesQuery struct {
	ProjectID  string
	WorktreeID string
	Query      string
	MaxMatches int
	Options    domain.SearchOptions
}

// ListFileIndexQuery describes a flat worktree file path index query for Quick Open.
type ListFileIndexQuery struct {
	ProjectID  string
	WorktreeID string
	MaxFiles   int
}

// FilesHandler serves read-only file tree, preview, and worktree search queries.
type FilesHandler struct {
	Roots  WorktreeRootResolver
	FS     domain.FilesystemPort
	Search domain.FileSearchPort
}

func (h FilesHandler) SearchFiles(ctx context.Context, q SearchFilesQuery) (domain.SearchResponse, error) {
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.SearchResponse{}, err
	}
	opts := q.Options
	if opts.MaxMatches <= 0 {
		opts.MaxMatches = q.MaxMatches
	}
	useAdvanced := opts.CaseSensitive || opts.Regex || opts.WholeWord ||
		strings.TrimSpace(opts.IncludeGlob) != "" || strings.TrimSpace(opts.ExcludeGlob) != ""
	if useAdvanced {
		if adv, ok := h.Search.(domain.AdvancedSearchPort); ok && adv != nil {
			return adv.SearchFilesWithOptions(ctx, root, q.Query, opts)
		}
		if adv, ok := h.FS.(domain.AdvancedSearchPort); ok && adv != nil {
			return adv.SearchFilesWithOptions(ctx, root, q.Query, opts)
		}
	}
	searcher := h.Search
	if searcher == nil {
		if s, ok := h.FS.(domain.FileSearchPort); ok {
			searcher = s
		}
	}
	if searcher == nil {
		return domain.SearchResponse{}, errors.New("workspace search adapter unavailable")
	}
	return searcher.SearchFiles(ctx, root, q.Query, q.MaxMatches)
}

func (h FilesHandler) ListFileIndex(ctx context.Context, q ListFileIndexQuery) (domain.FileIndexResponse, error) {
	indexer, ok := h.FS.(domain.FileIndexPort)
	if !ok || indexer == nil {
		return domain.FileIndexResponse{}, errors.New("workspace file index adapter unavailable")
	}
	root, err := h.Roots.Resolve(ctx, q.ProjectID, q.WorktreeID)
	if err != nil {
		return domain.FileIndexResponse{}, err
	}
	resp, err := indexer.ListFileIndex(ctx, root, q.MaxFiles)
	if err != nil {
		return domain.FileIndexResponse{}, err
	}
	resp.WorktreeID = strings.TrimSpace(q.WorktreeID)
	return resp, nil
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

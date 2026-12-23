package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domainws "github.com/MartinAndreev/conduit/internal/workspace"
)

type listFilesRequestDTO struct {
	ProjectID  string `json:"project_id" validate:"required,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	RelPath    string `json:"path" validate:"omitempty,max=1024"`
	Depth      int    `json:"depth" validate:"gte=1,lte=8"`
}

type readFileRequestDTO struct {
	ProjectID  string `json:"project_id" validate:"required,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	RelPath    string `json:"path" validate:"required,max=1024"`
}

type listChangesRequestDTO struct {
	ProjectID  string `json:"project_id" validate:"required,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
}

type searchFilesRequestDTO struct {
	ProjectID  string `json:"project_id" validate:"required,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Query      string `json:"q" validate:"required,min=1,max=256"`
	MaxMatches int    `json:"limit" validate:"omitempty,gte=1,lte=300"`
}

type saveFileRequestDTO struct {
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Path       string `json:"path" validate:"required,max=1024"`
	Content    string `json:"content"`
}

// filesQueryController handles strictly read-only worktree file tree, file
// preview, worktree search, live Git changes, and structured diff queries.
type filesQueryController struct {
	server *Server
}

// filesCommandController handles mutating worktree file writes.
type filesCommandController struct {
	server *Server
}

func (c filesQueryController) register(mux *http.ServeMux) {
	s := c.server
	mux.Handle("GET /api/v1/projects/{projectId}/files", s.requireBearer(http.HandlerFunc(c.listFiles)))
	mux.Handle("GET /api/v1/projects/{projectId}/file", s.requireBearer(http.HandlerFunc(c.readFile)))
	mux.Handle("GET /api/v1/projects/{projectId}/search", s.requireBearer(http.HandlerFunc(c.searchFiles)))
	mux.Handle("GET /api/v1/projects/{projectId}/changes", s.requireBearer(http.HandlerFunc(c.listChanges)))
	mux.Handle("GET /api/v1/projects/{projectId}/diff", s.requireBearer(http.HandlerFunc(c.readDiff)))
}

func (c filesCommandController) register(mux *http.ServeMux) {
	s := c.server
	mux.Handle("PUT /api/v1/projects/{projectId}/file", s.requireBearer(http.HandlerFunc(c.saveFile)))
}

func (c filesQueryController) requireQueries(w http.ResponseWriter) (*queries.FilesHandler, *queries.ChangesHandler) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return nil, nil
	}
	return &wb.Queries.Files, &wb.Queries.Changes
}

func (c filesQueryController) listFiles(w http.ResponseWriter, r *http.Request) {
	filesQ, _ := c.requireQueries(w)
	if filesQ == nil {
		return
	}
	q := r.URL.Query()
	depth := domainws.DefaultTreeDepth
	if raw := strings.TrimSpace(q.Get("depth")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "depth must be an integer")
			return
		}
		depth = n
	}
	dto := listFilesRequestDTO{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
		RelPath:    strings.TrimSpace(q.Get("path")),
		Depth:      depth,
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := filesQ.ListFiles(r.Context(), queries.ListFilesQuery{
		ProjectID:  dto.ProjectID,
		WorktreeID: dto.WorktreeID,
		RelPath:    dto.RelPath,
		Depth:      dto.Depth,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c filesQueryController) readFile(w http.ResponseWriter, r *http.Request) {
	filesQ, _ := c.requireQueries(w)
	if filesQ == nil {
		return
	}
	q := r.URL.Query()
	dto := readFileRequestDTO{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
		RelPath:    strings.TrimSpace(q.Get("path")),
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := filesQ.ReadFile(r.Context(), queries.ReadFileQuery{
		ProjectID:  dto.ProjectID,
		WorktreeID: dto.WorktreeID,
		RelPath:    dto.RelPath,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c filesQueryController) listChanges(w http.ResponseWriter, r *http.Request) {
	_, changesQ := c.requireQueries(w)
	if changesQ == nil {
		return
	}
	dto := listChangesRequestDTO{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(r.URL.Query().Get("worktree_id")),
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := changesQ.ListChanges(r.Context(), queries.ListChangesQuery{
		ProjectID:  dto.ProjectID,
		WorktreeID: dto.WorktreeID,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c filesQueryController) readDiff(w http.ResponseWriter, r *http.Request) {
	_, changesQ := c.requireQueries(w)
	if changesQ == nil {
		return
	}
	q := r.URL.Query()
	dto := readFileRequestDTO{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
		RelPath:    strings.TrimSpace(q.Get("path")),
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := changesQ.ReadFileDiff(r.Context(), queries.ReadFileDiffQuery{
		ProjectID:  dto.ProjectID,
		WorktreeID: dto.WorktreeID,
		RelPath:    dto.RelPath,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c filesQueryController) searchFiles(w http.ResponseWriter, r *http.Request) {
	filesQ, _ := c.requireQueries(w)
	if filesQ == nil {
		return
	}
	q := r.URL.Query()
	limit := 150
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	dto := searchFilesRequestDTO{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
		Query:      strings.TrimSpace(q.Get("q")),
		MaxMatches: limit,
	}
	if err := validateStruct(dto); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := filesQ.SearchFiles(r.Context(), queries.SearchFilesQuery{
		ProjectID:  dto.ProjectID,
		WorktreeID: dto.WorktreeID,
		Query:      dto.Query,
		MaxMatches: dto.MaxMatches,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c filesCommandController) saveFile(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	var req saveFileRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	saved, err := wb.Commands.Files.SaveFile(r.Context(), commands.SaveFileCommand{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
	})
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func writeWorkspaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainws.ErrPathDenied):
		writeError(w, http.StatusForbidden, "path_denied", err.Error())
	case errors.Is(err, domainws.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainws.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domainws.ErrNotGitRepo):
		writeError(w, http.StatusUnprocessableEntity, "not_git_repository", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "workspace_error", err.Error())
	}
}

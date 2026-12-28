package httpapi

import (
	"errors"
	"net/http"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	applsp "github.com/MartinAndreev/conduit/internal/app/lsp"
	domainlsp "github.com/MartinAndreev/conduit/internal/lsp"
)

type lspSyncRequestDTO struct {
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Path       string `json:"path" validate:"required,max=1024"`
	Content    string `json:"content"`
	Saved      bool   `json:"saved"`
}

type lspPositionRequestDTO struct {
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Path       string `json:"path" validate:"required,max=1024"`
	Content    string `json:"content"`
	Line       int    `json:"line" validate:"gte=0"`
	Character  int    `json:"character" validate:"gte=0"`
}

// lspQueryController serves read-only LSP profile discovery, completion,
// go-to-definition, and hover queries.
type lspQueryController struct {
	server *Server
}

// lspCommandController serves LSP document buffer synchronization (didOpen/didChange/didSave).
type lspCommandController struct {
	server *Server
}

func registerLSPControllers(s *Server, mux *http.ServeMux) {
	q := lspQueryController{server: s}
	c := lspCommandController{server: s}

	mux.Handle("GET /api/v1/lsp/profiles", s.requireBearer(http.HandlerFunc(q.listProfiles)))
	mux.Handle("PUT /api/v1/lsp/profiles", s.requireBearer(http.HandlerFunc(c.saveUserProfiles)))
	mux.Handle("POST /api/v1/projects/{projectId}/lsp/complete", s.requireBearer(http.HandlerFunc(q.complete)))
	mux.Handle("POST /api/v1/projects/{projectId}/lsp/definition", s.requireBearer(http.HandlerFunc(q.definition)))
	mux.Handle("POST /api/v1/projects/{projectId}/lsp/hover", s.requireBearer(http.HandlerFunc(q.hover)))
	mux.Handle("POST /api/v1/projects/{projectId}/lsp/signature-help", s.requireBearer(http.HandlerFunc(q.signatureHelp)))

	mux.Handle("POST /api/v1/projects/{projectId}/lsp/sync", s.requireBearer(http.HandlerFunc(c.syncDocument)))
}

func (c lspQueryController) listProfiles(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	q := r.URL.Query()
	profiles := svc.ListProfiles(r.Context(), strings.TrimSpace(q.Get("project_id")), strings.TrimSpace(q.Get("worktree_id")))
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

type saveLSPProfilesRequestDTO struct {
	Profiles []domainlsp.Profile `json:"profiles"`
}

func (c lspCommandController) saveUserProfiles(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req saveLSPProfilesRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	profiles, err := svc.SaveUserProfiles(r.Context(), req.Profiles)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

func (c lspCommandController) syncDocument(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req lspSyncRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := svc.SyncDocument(r.Context(), applsp.SyncRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
		Saved:      req.Saved,
	})
	if err != nil {
		writeLSPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c lspQueryController) complete(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req lspPositionRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	items, err := svc.Complete(r.Context(), applsp.PositionRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
		Line:       req.Line,
		Character:  req.Character,
	})
	if err != nil {
		writeLSPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c lspQueryController) definition(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req lspPositionRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	locs, err := svc.Definition(r.Context(), applsp.PositionRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
		Line:       req.Line,
		Character:  req.Character,
	})
	if err != nil {
		writeLSPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locs})
}

func (c lspQueryController) hover(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req lspPositionRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	hover, err := svc.Hover(r.Context(), applsp.PositionRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
		Line:       req.Line,
		Character:  req.Character,
	})
	if err != nil {
		writeLSPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hover": hover})
}

func (c lspQueryController) signatureHelp(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.LSP()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "lsp_unavailable", appdaemon.ErrLSPUnavailable.Error())
		return
	}
	var req lspPositionRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sig, err := svc.SignatureHelp(r.Context(), applsp.PositionRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		WorktreeID: strings.TrimSpace(req.WorktreeID),
		RelPath:    strings.TrimSpace(req.Path),
		Content:    req.Content,
		Line:       req.Line,
		Character:  req.Character,
	})
	if err != nil {
		writeLSPError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"signature": sig})
}

func writeLSPError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainlsp.ErrInvalidPath):
		writeError(w, http.StatusForbidden, "path_denied", err.Error())
	case errors.Is(err, domainlsp.ErrClosed):
		writeError(w, http.StatusServiceUnavailable, "lsp_draining", err.Error())
	default:
		writeWorkspaceError(w, err)
	}
}

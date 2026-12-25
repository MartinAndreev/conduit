package httpapi

import (
	"net/http"
	"strings"

	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
)

type projectSettingsController struct {
	server *Server
}

func registerProjectSettingsControllers(s *Server, mux *http.ServeMux) {
	c := projectSettingsController{server: s}
	mux.Handle("GET /api/v1/projects/settings", s.requireBearer(http.HandlerFunc(c.listAllSettings)))
	mux.Handle("GET /api/v1/projects/{projectId}/settings", s.requireBearer(http.HandlerFunc(c.getSettings)))
	mux.Handle("PUT /api/v1/projects/{projectId}/settings", s.requireBearer(http.HandlerFunc(c.updateSettings)))
}

type updateProjectSettingsRequest struct {
	DisplayName       string                    `json:"display_name" validate:"omitempty,max=160"`
	DefaultBaseBranch string                    `json:"default_base_branch" validate:"omitempty,max=160"`
	SetupCommand      string                    `json:"setup_command" validate:"omitempty,max=1024"`
	PMMappings        []projectdomain.PMMapping `json:"pm_mappings" validate:"omitempty,max=16"`
}

func (c projectSettingsController) listAllSettings(w http.ResponseWriter, _ *http.Request) {
	store := c.server.service.ProjectSettings()
	if store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"projects": map[string]projectdomain.ProjectSettings{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": store.GetAll()})
}

func (c projectSettingsController) getSettings(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "project_id is required")
		return
	}
	store := c.server.service.ProjectSettings()
	if store == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"settings": projectdomain.ProjectSettings{ProjectID: projectID},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": store.Get(projectID),
	})
}

func (c projectSettingsController) updateSettings(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if projectID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "project_id is required")
		return
	}
	store := c.server.service.ProjectSettings()
	if store == nil {
		writeError(w, http.StatusServiceUnavailable, "project_settings_unavailable", "project settings store is unavailable")
		return
	}
	var req updateProjectSettingsRequest
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	saved, err := store.Upsert(projectdomain.ProjectSettings{
		ProjectID:         projectID,
		DisplayName:       req.DisplayName,
		DefaultBaseBranch: req.DefaultBaseBranch,
		SetupCommand:      req.SetupCommand,
		PMMappings:        req.PMMappings,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "project_settings_save_failed", err.Error())
		return
	}
	if bus := c.server.service.Bus(); bus != nil {
		_, _ = bus.Publish("project.settings.updated", map[string]any{
			"project_id": projectID,
			"settings":   saved,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

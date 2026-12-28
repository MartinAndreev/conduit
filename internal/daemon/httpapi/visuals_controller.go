package httpapi

import (
	"errors"
	"net/http"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
)

type visualsQueryController struct {
	server *Server
}

func registerVisualControllers(s *Server, mux *http.ServeMux) {
	q := visualsQueryController{server: s}
	mux.Handle("GET /api/v1/visuals/{visualId}", s.requireBearer(http.HandlerFunc(q.getVisual)))
}

func (c visualsQueryController) getVisual(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Visuals()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "visuals_unavailable", appdaemon.ErrVisualsUnavailable.Error())
		return
	}
	visualID := strings.TrimSpace(r.PathValue("visualId"))
	vis, err := svc.Get(r.Context(), visualID)
	if err != nil {
		if errors.Is(err, appvisuals.ErrNotFound) {
			writeError(w, http.StatusNotFound, "visual_not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "visual_read_failed", err.Error())
		return
	}

	etag := `"` + vis.Revision + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm == etag || inm == "W/"+etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, vis)
}

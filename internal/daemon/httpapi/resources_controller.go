package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	appresources "github.com/MartinAndreev/conduit/internal/app/resources"
)

func (s *Server) handleGetSystemResources(w http.ResponseWriter, r *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	snap, err := resSvc.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "resources_snapshot_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type evictSessionRequest struct {
	ConversationID string `json:"conversation_id"`
	BotID          string `json:"bot_id"`
}

func (s *Server) handleEvictResourceSession(w http.ResponseWriter, r *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	var req evictSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request payload")
		return
	}
	cid := strings.TrimSpace(req.ConversationID)
	bid := strings.TrimSpace(req.BotID)
	if cid == "" && bid == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "conversation_id or bot_id is required")
		return
	}
	evicted := resSvc.EvictSession(cid, bid)
	writeJSON(w, http.StatusOK, map[string]any{
		"evicted": evicted,
	})
}

func (s *Server) handleListWorktreeCleanupCandidates(w http.ResponseWriter, r *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	candidates := resSvc.ListCleanupCandidates(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"candidates": candidates,
	})
}

func (s *Server) handleStartWorktreeCleanup(w http.ResponseWriter, r *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	var req appresources.StartCleanupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid cleanup request payload")
		return
	}
	job, err := resSvc.StartBulkCleanup(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cleanup_invalid", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleListWorktreeCleanupJobs(w http.ResponseWriter, _ *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": resSvc.ListCleanupJobs(),
	})
}

func (s *Server) handleGetWorktreeCleanupJob(w http.ResponseWriter, r *http.Request) {
	resSvc := s.service.Resources()
	if resSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "resources_unavailable", "resource monitor service is not configured")
		return
	}
	job, err := resSvc.GetCleanupJob(r.PathValue("jobId"))
	if err != nil {
		if errors.Is(err, appresources.ErrCleanupJobNotFound) {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "cleanup_get_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, job)
}

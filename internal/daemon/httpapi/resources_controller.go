package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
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

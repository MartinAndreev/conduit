package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func (s *Server) handleGetStorageRetention(w http.ResponseWriter, r *http.Request) {
	retSvc := s.service.Retention()
	if retSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "retention_unavailable", "storage retention service is not configured")
		return
	}
	snap, err := retSvc.GetSnapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "retention_snapshot_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleUpdateStorageRetention(w http.ResponseWriter, r *http.Request) {
	retSvc := s.service.Retention()
	if retSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "retention_unavailable", "storage retention service is not configured")
		return
	}
	var policy turso.RetentionPolicy
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&policy); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid retention policy payload")
		return
	}
	snap, err := retSvc.UpdatePolicy(r.Context(), policy)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "retention_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handlePurgeStorageRetention(w http.ResponseWriter, r *http.Request) {
	retSvc := s.service.Retention()
	if retSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "retention_unavailable", "storage retention service is not configured")
		return
	}
	resp, err := retSvc.RunPurgeNow(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "retention_purge_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

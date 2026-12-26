package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	appawake "github.com/MartinAndreev/conduit/internal/app/awake"
)

func (s *Server) handleGetSystemAwake(w http.ResponseWriter, _ *http.Request) {
	awakeSvc := s.service.Awake()
	if awakeSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "awake_unavailable", "keep-awake service is not configured")
		return
	}
	writeJSON(w, http.StatusOK, awakeSvc.Status())
}

func (s *Server) handleUpdateSystemAwake(w http.ResponseWriter, r *http.Request) {
	awakeSvc := s.service.Awake()
	if awakeSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "awake_unavailable", "keep-awake service is not configured")
		return
	}
	var req appawake.UpdateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid awake settings payload")
		return
	}
	st, err := awakeSvc.Update(req)
	if err != nil {
		if errors.Is(err, appawake.ErrInvalidMode) {
			writeError(w, http.StatusBadRequest, "invalid_mode", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "awake_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

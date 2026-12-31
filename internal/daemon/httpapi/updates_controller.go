package httpapi

import (
	"errors"
	"net/http"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	"github.com/MartinAndreev/conduit/internal/updates"
)

// updatesController shows whether there is a newer Conduit and installs it.
type updatesController struct{ server *Server }

func registerUpdateControllers(s *Server, mux *http.ServeMux) {
	c := updatesController{server: s}
	handle := func(pattern string, handler func(*appupdates.Service, http.ResponseWriter, *http.Request)) {
		mux.Handle(pattern, s.requireBearer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			svc := s.service.Updates()
			if svc == nil {
				writeError(w, http.StatusServiceUnavailable, "updates_unavailable", appdaemon.ErrUpdatesUnavailable.Error())
				return
			}
			handler(svc, w, r)
		})))
	}
	handle("GET /api/v1/updates", c.status)
	handle("POST /api/v1/updates/check", c.check)
	handle("PUT /api/v1/updates/settings", c.settings)
	handle("PUT /api/v1/updates/news", c.news)
	handle("POST /api/v1/updates/install", c.install)
	handle("POST /api/v1/updates/restart", c.restart)
}

func (c updatesController) status(svc *appupdates.Service, w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, svc.Status())
}

func (c updatesController) check(svc *appupdates.Service, w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, svc.Check())
}

type updateSettingsCommand struct {
	Automatic *bool `json:"automatic" validate:"required"`
}

func (c updatesController) settings(svc *appupdates.Service, w http.ResponseWriter, r *http.Request) {
	if !c.requireHuman(w, r) {
		return
	}
	var cmd updateSettingsCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	status, err := svc.SetAutomatic(*cmd.Automatic)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_not_saved", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// updateVersionCommand names the version that the user saw.
type updateVersionCommand struct {
	Version string `json:"version" validate:"required,max=64"`
}

// news remembers whose news the user saw, so that no window shows them again.
func (c updatesController) news(svc *appupdates.Service, w http.ResponseWriter, r *http.Request) {
	if !c.requireHuman(w, r) {
		return
	}
	var cmd updateVersionCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	status, err := svc.SeeNews(cmd.Version)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_not_saved", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (c updatesController) install(svc *appupdates.Service, w http.ResponseWriter, r *http.Request) {
	c.change(w, r, svc.Install)
}

// restart ends this daemon and starts the downloaded version.
func (c updatesController) restart(svc *appupdates.Service, w http.ResponseWriter, r *http.Request) {
	c.change(w, r, svc.Restart)
}

func (c updatesController) change(w http.ResponseWriter, r *http.Request, act func(version string) (appupdates.Status, error)) {
	if !c.requireHuman(w, r) {
		return
	}
	var cmd updateVersionCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	status, err := act(cmd.Version)
	switch {
	case err == nil:
		writeJSON(w, http.StatusAccepted, status)
	case errors.Is(err, updates.ErrNotOffered):
		writeError(w, http.StatusConflict, "update_not_offered", err.Error())
	case errors.Is(err, updates.ErrNotReady):
		writeError(w, http.StatusConflict, "update_not_ready", err.Error())
	case errors.Is(err, updates.ErrInProgress):
		writeError(w, http.StatusConflict, "update_in_progress", err.Error())
	case errors.Is(err, updates.ErrManualOnly):
		writeError(w, http.StatusConflict, "update_manual_only", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "update_failed", err.Error())
	}
}

func (c updatesController) requireHuman(w http.ResponseWriter, r *http.Request) bool {
	if c.server.isHumanRequest(r) {
		return true
	}
	writeError(w, http.StatusForbidden, "human_approval_required", "only a person can update Conduit")
	return false
}

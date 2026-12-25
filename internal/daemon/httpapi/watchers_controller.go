package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	domainwatchers "github.com/MartinAndreev/conduit/internal/watchers"
)

func registerWatcherControllers(s *Server, mux *http.ServeMux) {
	(watcherQueryController{server: s}).register(mux)
	(watcherCommandController{server: s}).register(mux)
}

type watcherQueryController struct{ server *Server }

func (c watcherQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/watchers", c.server.requireBearer(http.HandlerFunc(c.list)))
}

func (c watcherQueryController) list(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Watchers()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "watchers_unavailable", appdaemon.ErrWatchersUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	threadID := strings.TrimSpace(r.PathValue("threadId"))
	includeClosed := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("include_closed")), "true")
	list := svc.List(projectID, threadID, includeClosed)
	writeJSON(w, http.StatusOK, map[string]any{"watchers": list})
}

type watcherCommandController struct{ server *Server }

func (c watcherCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/watchers", c.server.requireBearer(http.HandlerFunc(c.create)))
	mux.Handle("DELETE /api/v1/watchers/{watcherId}", c.server.requireBearer(http.HandlerFunc(c.cancel)))
}

type createWatcherCommand struct {
	Kind          string `json:"kind" validate:"required,oneof=timer pr_ci bot_turn terminal_idle"`
	TargetBotID   string `json:"target_bot_id" validate:"required,max=128"`
	Prompt        string `json:"prompt" validate:"required,max=4096"`
	DelaySeconds  int    `json:"delay_seconds" validate:"omitempty,min=5,max=86400"`
	RunAt         string `json:"run_at" validate:"omitempty,max=64"`
	TTLSeconds    int    `json:"ttl_seconds" validate:"omitempty,min=60,max=86400"`
	PRNumber      int    `json:"pr_number" validate:"omitempty,min=1"`
	CICondition   string `json:"ci_condition" validate:"omitempty,oneof=finished passed failed"`
	TriggerBotID  string `json:"trigger_bot_id" validate:"omitempty,max=128"`
	TerminalID    string `json:"terminal_id" validate:"omitempty,max=128"`
	OutputPattern string `json:"output_pattern" validate:"omitempty,max=256"`
}

func (c watcherCommandController) create(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Watchers()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "watchers_unavailable", appdaemon.ErrWatchersUnavailable.Error())
		return
	}
	var cmd createWatcherCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var runAtPtr *time.Time
	if raw := strings.TrimSpace(cmd.RunAt); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "run_at must be RFC3339")
			return
		}
		utc := parsed.UTC()
		runAtPtr = &utc
	}
	created, err := svc.Create(r.Context(), appwatchers.CreateRequest{
		ProjectID:        strings.TrimSpace(r.PathValue("projectId")),
		ThreadID:         strings.TrimSpace(r.PathValue("threadId")),
		RequestedByBotID: "human",
		TargetBotID:      cmd.TargetBotID,
		Kind:             domainwatchers.Kind(cmd.Kind),
		Prompt:           cmd.Prompt,
		DelaySeconds:     cmd.DelaySeconds,
		RunAt:            runAtPtr,
		TTLSeconds:       cmd.TTLSeconds,
		PRNumber:         cmd.PRNumber,
		CICondition:      domainwatchers.CICondition(cmd.CICondition),
		TriggerBotID:     cmd.TriggerBotID,
		TerminalID:       cmd.TerminalID,
		OutputPattern:    cmd.OutputPattern,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "invalid_watcher"
		if errors.Is(err, domainwatchers.ErrLimitReached) {
			status = http.StatusConflict
			code = "limit_reached"
		}
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (c watcherCommandController) cancel(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Watchers()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "watchers_unavailable", appdaemon.ErrWatchersUnavailable.Error())
		return
	}
	watcherID := strings.TrimSpace(r.PathValue("watcherId"))
	cancelled, err := svc.Cancel(watcherID, "cancelled by user")
	if err != nil {
		if errors.Is(err, domainwatchers.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "watcher_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cancelled)
}

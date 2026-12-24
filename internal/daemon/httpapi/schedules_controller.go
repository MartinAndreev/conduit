package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appschedules "github.com/MartinAndreev/conduit/internal/app/schedules"
	"github.com/MartinAndreev/conduit/internal/schedules"
)

// registerScheduleControllers registers strictly separated CQRS query and command
// controllers for Global & Project Scheduled Tasks (CON-19 / Spec 021).
func registerScheduleControllers(s *Server, mux *http.ServeMux) {
	(schedulesQueryController{server: s}).register(mux)
	(schedulesCommandController{server: s}).register(mux)
}

type schedulesQueryController struct{ server *Server }

func (c schedulesQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/schedules", c.server.requireBearer(http.HandlerFunc(c.listSchedules)))
	mux.Handle("GET /api/v1/schedules/runs", c.server.requireBearer(http.HandlerFunc(c.listRuns)))
}

func (c schedulesQueryController) listSchedules(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	q := r.URL.Query()
	items, err := svc.List(r.Context(), schedules.ScheduleFilter{
		Scope:     schedules.Scope(strings.TrimSpace(q.Get("scope"))),
		ProjectID: strings.TrimSpace(q.Get("project_id")),
	})
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"schedules":     items,
		"global_paused": svc.IsGlobalPaused(),
	})
}

func (c schedulesQueryController) listRuns(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	runs, err := svc.ListRuns(r.Context(), schedules.RunFilter{
		ScheduleID: strings.TrimSpace(q.Get("schedule_id")),
		ProjectID:  strings.TrimSpace(q.Get("project_id")),
		Limit:      limit,
	})
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

type schedulesCommandController struct{ server *Server }

func (c schedulesCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/schedules", c.server.requireBearer(http.HandlerFunc(c.createSchedule)))
	mux.Handle("PATCH /api/v1/schedules/{scheduleId}", c.server.requireBearer(http.HandlerFunc(c.updateSchedule)))
	mux.Handle("DELETE /api/v1/schedules/{scheduleId}", c.server.requireBearer(http.HandlerFunc(c.deleteSchedule)))
	mux.Handle("POST /api/v1/schedules/{scheduleId}/run", c.server.requireBearer(http.HandlerFunc(c.runNow)))
	mux.Handle("POST /api/v1/schedules/pause-all", c.server.requireBearer(http.HandlerFunc(c.pauseAll)))
}

type createScheduleCommand struct {
	Scope            string                 `json:"scope" validate:"omitempty,oneof=global project"`
	ProjectID        string                 `json:"project_id" validate:"omitempty,max=256"`
	Name             string                 `json:"name" validate:"required,max=256"`
	Prompt           string                 `json:"prompt" validate:"required,max=16384"`
	TargetBotID      string                 `json:"target_bot_id" validate:"omitempty,max=64"`
	TargetThreadID   string                 `json:"target_thread_id" validate:"omitempty,max=256"`
	HarnessID        string                 `json:"harness_id" validate:"omitempty,max=64"`
	ExecutionMode    string                 `json:"execution_mode" validate:"omitempty,oneof=read_only action_worktree"`
	Spec             schedules.ScheduleSpec `json:"spec"`
	WakePolicy       string                 `json:"wake_policy" validate:"omitempty,oneof=skip run_on_wake"`
	WakeGraceSeconds int64                  `json:"wake_grace_seconds" validate:"omitempty,min=0"`
	Enabled          *bool                  `json:"enabled"`
}

func (c schedulesCommandController) createSchedule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	var cmd createScheduleCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	created, err := svc.Create(r.Context(), appschedules.CreateScheduleRequest{
		Scope:            schedules.Scope(cmd.Scope),
		ProjectID:        cmd.ProjectID,
		Name:             cmd.Name,
		Prompt:           cmd.Prompt,
		TargetBotID:      cmd.TargetBotID,
		TargetThreadID:   cmd.TargetThreadID,
		HarnessID:        cmd.HarnessID,
		ExecutionMode:    schedules.ExecutionMode(cmd.ExecutionMode),
		Spec:             cmd.Spec,
		WakePolicy:       schedules.WakePolicy(cmd.WakePolicy),
		WakeGraceSeconds: cmd.WakeGraceSeconds,
		Enabled:          cmd.Enabled,
	})
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type updateScheduleCommand struct {
	Name             *string                 `json:"name" validate:"omitempty,max=256"`
	Prompt           *string                 `json:"prompt" validate:"omitempty,max=16384"`
	TargetBotID      *string                 `json:"target_bot_id" validate:"omitempty,max=64"`
	TargetThreadID   *string                 `json:"target_thread_id" validate:"omitempty,max=256"`
	HarnessID        *string                 `json:"harness_id" validate:"omitempty,max=64"`
	ExecutionMode    *string                 `json:"execution_mode" validate:"omitempty,oneof=read_only action_worktree"`
	Spec             *schedules.ScheduleSpec `json:"spec"`
	WakePolicy       *string                 `json:"wake_policy" validate:"omitempty,oneof=skip run_on_wake"`
	WakeGraceSeconds *int64                  `json:"wake_grace_seconds" validate:"omitempty,min=0"`
	Enabled          *bool                   `json:"enabled"`
	ExpectedVersion  int64                   `json:"expected_version" validate:"omitempty,min=0"`
}

func (c schedulesCommandController) updateSchedule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	scheduleID := strings.TrimSpace(r.PathValue("scheduleId"))
	var cmd updateScheduleCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var modePtr *schedules.ExecutionMode
	if cmd.ExecutionMode != nil {
		m := schedules.ExecutionMode(*cmd.ExecutionMode)
		modePtr = &m
	}
	var wakePtr *schedules.WakePolicy
	if cmd.WakePolicy != nil {
		wp := schedules.WakePolicy(*cmd.WakePolicy)
		wakePtr = &wp
	}
	updated, err := svc.Update(r.Context(), appschedules.UpdateScheduleRequest{
		ID:               scheduleID,
		Name:             cmd.Name,
		Prompt:           cmd.Prompt,
		TargetBotID:      cmd.TargetBotID,
		TargetThreadID:   cmd.TargetThreadID,
		HarnessID:        cmd.HarnessID,
		ExecutionMode:    modePtr,
		Spec:             cmd.Spec,
		WakePolicy:       wakePtr,
		WakeGraceSeconds: cmd.WakeGraceSeconds,
		Enabled:          cmd.Enabled,
		ExpectedVersion:  cmd.ExpectedVersion,
	})
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (c schedulesCommandController) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	scheduleID := strings.TrimSpace(r.PathValue("scheduleId"))
	if err := svc.Delete(r.Context(), scheduleID); err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": scheduleID})
}

func (c schedulesCommandController) runNow(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	scheduleID := strings.TrimSpace(r.PathValue("scheduleId"))
	run, err := svc.RunNow(r.Context(), scheduleID)
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

type pauseAllSchedulesCommand struct {
	Paused bool `json:"paused"`
}

func (c schedulesCommandController) pauseAll(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Schedules()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "schedules_unavailable", appdaemon.ErrSchedulesUnavailable.Error())
		return
	}
	var cmd pauseAllSchedulesCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	paused := svc.SetGlobalPaused(cmd.Paused)
	if autoSvc := c.server.service.Automations(); autoSvc != nil {
		_ = autoSvc.SetGlobalPaused(r.Context(), cmd.Paused)
	}
	writeJSON(w, http.StatusOK, map[string]any{"global_paused": paused})
}

func writeScheduleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, schedules.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, schedules.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, schedules.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "schedules_error", err.Error())
	}
}

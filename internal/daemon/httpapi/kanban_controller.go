package httpapi

import (
	"errors"
	"net/http"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	"github.com/MartinAndreev/conduit/internal/kanban"
)

// registerKanbanControllers registers strictly separated CQRS query and command
// controllers for Conduit's Global & Per-Project Kanban board (CON-16 / Spec 020).
func registerKanbanControllers(s *Server, mux *http.ServeMux) {
	(kanbanQueryController{server: s}).register(mux)
	(kanbanCommandController{server: s}).register(mux)
}

type kanbanQueryController struct{ server *Server }

func (c kanbanQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/kanban/board", c.server.requireBearer(http.HandlerFunc(c.getBoard)))
}

func (c kanbanQueryController) getBoard(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	q := r.URL.Query()
	includeExternal := true
	if raw := strings.TrimSpace(q.Get("include_external")); raw != "" {
		includeExternal = strings.EqualFold(raw, "true") || raw == "1"
	}
	view, err := svc.GetBoard(r.Context(), appkanban.BoardQuery{
		ProjectID:       strings.TrimSpace(q.Get("project_id")),
		Provider:        strings.TrimSpace(q.Get("provider")),
		IncludeExternal: includeExternal,
	})
	if err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type kanbanCommandController struct{ server *Server }

func (c kanbanCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/projects/{projectId}/kanban/cards", c.server.requireBearer(http.HandlerFunc(c.createCard)))
	mux.Handle("PATCH /api/v1/projects/{projectId}/kanban/cards/{cardId}", c.server.requireBearer(http.HandlerFunc(c.updateCard)))
	mux.Handle("POST /api/v1/projects/{projectId}/kanban/cards/{cardId}/move", c.server.requireBearer(http.HandlerFunc(c.moveCard)))
	mux.Handle("DELETE /api/v1/projects/{projectId}/kanban/cards/{cardId}", c.server.requireBearer(http.HandlerFunc(c.deleteCard)))
	mux.Handle("POST /api/v1/projects/{projectId}/kanban/cards/{cardId}/open-thread", c.server.requireBearer(http.HandlerFunc(c.openThread)))
}

type createKanbanCardCommand struct {
	Key              string   `json:"key" validate:"omitempty,max=64"`
	Title            string   `json:"title" validate:"required,max=512"`
	Description      string   `json:"description" validate:"omitempty,max=16384"`
	Status           string   `json:"status" validate:"omitempty,oneof=backlog in_progress in_review done"`
	Priority         int      `json:"priority" validate:"omitempty,min=0,max=4"`
	Labels           []string `json:"labels" validate:"omitempty,max=16,dive,max=64"`
	Assignee         string   `json:"assignee" validate:"omitempty,max=128"`
	ExternalProvider string   `json:"external_provider" validate:"omitempty,max=64"`
	ExternalID       string   `json:"external_id" validate:"omitempty,max=128"`
	ExternalURL      string   `json:"external_url" validate:"omitempty,max=2048"`
}

func (c kanbanCommandController) createCard(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	var cmd createKanbanCardCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	card, err := svc.CreateCard(r.Context(), appkanban.CreateCardRequest{
		ProjectID:        projectID,
		Key:              cmd.Key,
		Title:            cmd.Title,
		Description:      cmd.Description,
		Status:           kanban.Status(cmd.Status),
		Priority:         cmd.Priority,
		Labels:           cmd.Labels,
		Assignee:         cmd.Assignee,
		ExternalProvider: cmd.ExternalProvider,
		ExternalID:       cmd.ExternalID,
		ExternalURL:      cmd.ExternalURL,
	})
	if err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, card)
}

type updateKanbanCardCommand struct {
	Title            *string  `json:"title" validate:"omitempty,max=512"`
	Description      *string  `json:"description" validate:"omitempty,max=16384"`
	Status           *string  `json:"status" validate:"omitempty,oneof=backlog in_progress in_review done"`
	Priority         *int     `json:"priority" validate:"omitempty,min=1,max=4"`
	Position         *int64   `json:"position" validate:"omitempty,min=0"`
	Labels           []string `json:"labels" validate:"omitempty,max=16,dive,max=64"`
	HasLabels        bool     `json:"has_labels"`
	Assignee         *string  `json:"assignee" validate:"omitempty,max=128"`
	LinkedThreadID   *string  `json:"linked_thread_id" validate:"omitempty,max=256"`
	ExternalProvider *string  `json:"external_provider" validate:"omitempty,max=64"`
	ExternalID       *string  `json:"external_id" validate:"omitempty,max=128"`
	ExternalURL      *string  `json:"external_url" validate:"omitempty,max=2048"`
	ExpectedVersion  int64    `json:"expected_version" validate:"omitempty,min=1"`
}

func (c kanbanCommandController) updateCard(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	cardID := strings.TrimSpace(r.PathValue("cardId"))
	var cmd updateKanbanCardCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	var stPtr *kanban.Status
	if cmd.Status != nil {
		st := kanban.Status(*cmd.Status)
		stPtr = &st
	}
	hasLabels := cmd.HasLabels || cmd.Labels != nil
	card, err := svc.UpdateCard(r.Context(), appkanban.UpdateCardRequest{
		ProjectID:        projectID,
		CardID:           cardID,
		Title:            cmd.Title,
		Description:      cmd.Description,
		Status:           stPtr,
		Priority:         cmd.Priority,
		Position:         cmd.Position,
		Labels:           cmd.Labels,
		HasLabels:        hasLabels,
		Assignee:         cmd.Assignee,
		LinkedThreadID:   cmd.LinkedThreadID,
		ExternalProvider: cmd.ExternalProvider,
		ExternalID:       cmd.ExternalID,
		ExternalURL:      cmd.ExternalURL,
		ExpectedVersion:  cmd.ExpectedVersion,
	})
	if err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

type moveKanbanCardCommand struct {
	Status          string `json:"status" validate:"required,oneof=backlog in_progress in_review done"`
	Position        int64  `json:"position" validate:"omitempty,min=0"`
	ExpectedVersion int64  `json:"expected_version" validate:"omitempty,min=0"`
}

func (c kanbanCommandController) moveCard(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	cardID := strings.TrimSpace(r.PathValue("cardId"))
	var cmd moveKanbanCardCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	card, err := svc.MoveCard(r.Context(), appkanban.MoveCardRequest{
		ProjectID:       projectID,
		CardID:          cardID,
		TargetStatus:    kanban.Status(cmd.Status),
		TargetPosition:  cmd.Position,
		ExpectedVersion: cmd.ExpectedVersion,
	})
	if err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (c kanbanCommandController) deleteCard(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	cardID := strings.TrimSpace(r.PathValue("cardId"))
	if err := svc.DeleteCard(r.Context(), projectID, cardID); err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": cardID})
}

type openCardThreadCommand struct {
	Title            string `json:"title" validate:"omitempty,max=512"`
	ExternalProvider string `json:"external_provider" validate:"omitempty,max=64"`
	ExternalID       string `json:"external_id" validate:"omitempty,max=128"`
}

func (c kanbanCommandController) openThread(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Kanban()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "kanban_unavailable", appdaemon.ErrKanbanUnavailable.Error())
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	cardID := strings.TrimSpace(r.PathValue("cardId"))
	var cmd openCardThreadCommand
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	th, created, err := svc.OpenOrCreateThread(r.Context(), appkanban.OpenCardThreadRequest{
		ProjectID:        projectID,
		CardID:           cardID,
		Title:            cmd.Title,
		ExternalProvider: cmd.ExternalProvider,
		ExternalID:       cmd.ExternalID,
	})
	if err != nil {
		writeKanbanError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"thread":  th,
		"created": created,
	})
}

func writeKanbanError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kanban.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, kanban.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, kanban.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "kanban_error", err.Error())
	}
}

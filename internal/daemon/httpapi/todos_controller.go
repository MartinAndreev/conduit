package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

type createTodoBodyDTO struct {
	Title      string `json:"title" validate:"required,min=1,max=4096"`
	Details    string `json:"details" validate:"omitempty,max=4096"`
	OwnerBotID string `json:"owner_bot_id" validate:"omitempty,max=256"`
}

type updateTodoBodyDTO struct {
	Title           string                  `json:"title" validate:"omitempty,max=4096"`
	Details         string                  `json:"details" validate:"omitempty,max=4096"`
	Status          projectstate.TodoStatus `json:"status" validate:"omitempty,oneof=pending in_progress blocked done cancelled"`
	OwnerBotID      string                  `json:"owner_bot_id" validate:"omitempty,max=256"`
	BlockerReason   string                  `json:"blocker_reason" validate:"omitempty,max=4096"`
	ExpectedVersion int64                   `json:"expected_version" validate:"gte=0"`
}

// todosQueryController handles read-only TODO and handover queries.
type todosQueryController struct {
	server *Server
}

// todosCommandController handles state-mutating TODO write commands.
type todosCommandController struct {
	server *Server
}

func registerTodoControllers(s *Server, mux *http.ServeMux) {
	q := todosQueryController{server: s}
	cmd := todosCommandController{server: s}

	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/todos", s.requireBearer(http.HandlerFunc(q.listTodos)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/handovers", s.requireBearer(http.HandlerFunc(q.listHandovers)))

	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/todos", s.requireBearer(http.HandlerFunc(cmd.createTodo)))
	mux.Handle("PATCH /api/v1/projects/{projectId}/threads/{threadId}/todos/{todoId}", s.requireBearer(http.HandlerFunc(cmd.updateTodo)))
	mux.Handle("DELETE /api/v1/projects/{projectId}/threads/{threadId}/todos/{todoId}", s.requireBearer(http.HandlerFunc(cmd.deleteTodo)))
}

func (c todosQueryController) listTodos(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.Todos.ListTodos(r.Context(), queries.ListTodosQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"todos": items})
}

func (c todosQueryController) listHandovers(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := wb.Queries.Todos.ListHandovers(r.Context(), queries.ListHandoversQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
		Limit:     limit,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"handovers": items})
}

func (c todosCommandController) requireWritable(w http.ResponseWriter) *commands.TodosHandler {
	if c.server.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return nil
	}
	return &wb.Commands.Todos
}

func (c todosCommandController) createTodo(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body createTodoBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	created, err := h.CreateTodo(r.Context(), commands.CreateTodoCommand{
		ProjectID:  r.PathValue("projectId"),
		ThreadID:   r.PathValue("threadId"),
		Title:      body.Title,
		Details:    body.Details,
		OwnerBotID: body.OwnerBotID,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (c todosCommandController) updateTodo(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body updateTodoBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	updated, err := h.UpdateTodo(r.Context(), commands.UpdateTodoCommand{
		ProjectID:       r.PathValue("projectId"),
		TodoID:          r.PathValue("todoId"),
		Title:           body.Title,
		Details:         body.Details,
		Status:          body.Status,
		OwnerBotID:      body.OwnerBotID,
		BlockerReason:   body.BlockerReason,
		ExpectedVersion: body.ExpectedVersion,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (c todosCommandController) deleteTodo(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	if err := h.DeleteTodo(r.Context(), commands.DeleteTodoCommand{
		ProjectID: r.PathValue("projectId"),
		TodoID:    r.PathValue("todoId"),
	}); err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func writeProjectStateError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, projectstate.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, projectstate.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, projectstate.ErrDuplicateSlug):
		writeError(w, http.StatusConflict, "duplicate_slug", err.Error())
	case errors.Is(err, projectstate.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "project_state_error", err.Error())
	}
}

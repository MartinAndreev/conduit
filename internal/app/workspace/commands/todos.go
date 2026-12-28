// Package commands owns write/mutation CQRS command handlers for Conduit's
// Workbench UI. Each command validates rules, applies redaction, persists
// changes, and emits live event bus updates.
package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

// CreateTodoCommand creates one thread TODO item.
type CreateTodoCommand struct {
	ProjectID  string
	ThreadID   string
	Title      string
	Details    string
	OwnerBotID string
}

// UpdateTodoCommand updates an existing thread TODO item.
type UpdateTodoCommand struct {
	ProjectID       string
	TodoID          string
	Title           string
	Details         string
	Status          projectstate.TodoStatus
	OwnerBotID      string
	BlockerReason   string
	ExpectedVersion int64
}

// DeleteTodoCommand deletes one thread TODO item.
type DeleteTodoCommand struct {
	ProjectID string
	TodoID    string
}

// TodosHandler owns all write commands for thread TODO items.
type TodosHandler struct {
	Todos        projectstate.TodoStore
	StateService projectstatesvc.Service
	Now          func() time.Time
	PublishLive  func(kind string, payload any)
}

func (h TodosHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h TodosHandler) emit(kind string, payload any) {
	if h.PublishLive != nil {
		h.PublishLive(kind, payload)
	}
}

func (h TodosHandler) CreateTodo(ctx context.Context, cmd CreateTodoCommand) (projectstate.Todo, error) {
	res, err := h.StateService.CreateTodo(ctx, projectstatesvc.CreateTodoRequest{
		ProjectID:  cmd.ProjectID,
		ThreadID:   cmd.ThreadID,
		Title:      cmd.Title,
		Details:    cmd.Details,
		Status:     projectstate.TodoPending,
		OwnerBotID: cmd.OwnerBotID,
		Now:        h.now(),
	})
	if err != nil {
		return projectstate.Todo{}, err
	}
	if res.Decision.Kind != projectstate.TodoWriteAllowed {
		return projectstate.Todo{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.todo_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"thread_id":  cmd.ThreadID,
		"todo_id":    res.Todo.ID,
	})
	return res.Todo, nil
}

func (h TodosHandler) UpdateTodo(ctx context.Context, cmd UpdateTodoCommand) (projectstate.Todo, error) {
	if h.Todos == nil {
		return projectstate.Todo{}, projectstate.ErrNotFound
	}
	existing, err := h.Todos.Get(ctx, cmd.ProjectID, cmd.TodoID)
	if err != nil {
		return projectstate.Todo{}, err
	}
	title := cmd.Title
	if strings.TrimSpace(title) == "" {
		title = existing.Title
	}
	status := cmd.Status
	if status == "" {
		status = existing.Status
	}
	expectedVer := cmd.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	details := cmd.Details
	if details == "" {
		details = existing.Details
	}
	owner := cmd.OwnerBotID
	if owner == "" {
		owner = existing.OwnerBotID
	}
	res, err := h.StateService.UpdateTodo(ctx, projectstatesvc.UpdateTodoRequest{
		ID:              cmd.TodoID,
		ProjectID:       cmd.ProjectID,
		ThreadID:        existing.ThreadID,
		Ordinal:         existing.Ordinal,
		Title:           title,
		Details:         details,
		Status:          status,
		OwnerBotID:      owner,
		BlockerReason:   cmd.BlockerReason,
		ExpectedVersion: expectedVer,
		Now:             h.now(),
	})
	if err != nil {
		return projectstate.Todo{}, err
	}
	switch res.Decision.Kind {
	case projectstate.TodoWriteAllowed:
	case projectstate.TodoWriteVersionConflict:
		return projectstate.Todo{}, fmt.Errorf("%w: %s", projectstate.ErrVersionConflict, res.Decision.Reason)
	default:
		return projectstate.Todo{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.todo_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"thread_id":  res.Todo.ThreadID,
		"todo_id":    res.Todo.ID,
	})
	return res.Todo, nil
}

func (h TodosHandler) DeleteTodo(ctx context.Context, cmd DeleteTodoCommand) error {
	if h.Todos == nil {
		return projectstate.ErrNotFound
	}
	if err := h.Todos.Delete(ctx, cmd.ProjectID, cmd.TodoID); err != nil {
		return err
	}
	h.emit("workbench.todo_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"todo_id":    cmd.TodoID,
	})
	return nil
}

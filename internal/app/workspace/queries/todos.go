package queries

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ListTodosQuery lists TODO items for one thread.
type ListTodosQuery struct {
	ProjectID string
	ThreadID  string
}

// ListHandoversQuery lists handover checkpoints for one thread.
type ListHandoversQuery struct {
	ProjectID string
	ThreadID  string
	Limit     int
}

// TodosHandler serves read-only thread TODO and handover queries.
type TodosHandler struct {
	Todos     projectstate.TodoStore
	Handovers projectstate.HandoverStore
}

func (h TodosHandler) ListTodos(ctx context.Context, q ListTodosQuery) ([]projectstate.Todo, error) {
	if h.Todos == nil {
		return []projectstate.Todo{}, nil
	}
	items, err := h.Todos.ListByThread(ctx, q.ProjectID, q.ThreadID, projectstate.TodoFilter{})
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.Todo{}, nil
	}
	return items, nil
}

func (h TodosHandler) ListHandovers(ctx context.Context, q ListHandoversQuery) ([]projectstate.Handover, error) {
	if h.Handovers == nil {
		return []projectstate.Handover{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	items, err := h.Handovers.ListByThread(ctx, q.ProjectID, q.ThreadID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.Handover{}, nil
	}
	return items, nil
}

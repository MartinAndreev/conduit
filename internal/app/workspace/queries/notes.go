package queries

import (
	"context"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ListNotesQuery lists Markdown notes for a project or thread.
type ListNotesQuery struct {
	ProjectID string
	ThreadID  string
	Limit     int
}

// NotesHandler serves read-only Markdown note queries.
type NotesHandler struct {
	Notes projectstate.NoteStore
}

func (h NotesHandler) ListNotes(ctx context.Context, q ListNotesQuery) ([]projectstate.Note, error) {
	if h.Notes == nil {
		return []projectstate.Note{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	items, err := h.Notes.List(ctx, projectstate.NoteFilter{
		ProjectID: q.ProjectID,
		ThreadID:  strings.TrimSpace(q.ThreadID),
		Limit:     limit,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.Note{}, nil
	}
	return items, nil
}

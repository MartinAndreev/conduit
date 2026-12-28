package queries

import (
	"context"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ListNotesQuery lists or searches Markdown notes for a project or thread.
type ListNotesQuery struct {
	ProjectID       string
	ThreadID        string
	OnlyProjectWide bool
	Query           string
	IncludeArchived bool
	Limit           int
}

// NotesHandler serves read-only Markdown note queries and note cross-links.
type NotesHandler struct {
	Notes      projectstate.NoteStore
	CrossLinks projectstate.CrossLinkStore
}

func (h NotesHandler) ListNotes(ctx context.Context, q ListNotesQuery) ([]projectstate.Note, error) {
	if h.Notes == nil {
		return []projectstate.Note{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if text := strings.TrimSpace(q.Query); text != "" {
		res, err := h.Notes.Search(ctx, projectstate.NoteSearchQuery{
			ProjectID:       q.ProjectID,
			Text:            text,
			IncludeArchived: q.IncludeArchived,
			ScanLimit:       limit * 4,
		})
		if err != nil {
			return nil, err
		}
		threadID := strings.TrimSpace(q.ThreadID)
		items := make([]projectstate.Note, 0, len(res.Hits))
		for _, hit := range res.Hits {
			if q.OnlyProjectWide && hit.Note.ThreadID != "" {
				continue
			}
			if threadID != "" && hit.Note.ThreadID != "" && hit.Note.ThreadID != threadID {
				continue
			}
			items = append(items, hit.Note)
			if len(items) >= limit {
				break
			}
		}
		return items, nil
	}

	items, err := h.Notes.List(ctx, projectstate.NoteFilter{
		ProjectID:       q.ProjectID,
		ThreadID:        strings.TrimSpace(q.ThreadID),
		OnlyProjectWide: q.OnlyProjectWide,
		IncludeArchived: q.IncludeArchived,
		Limit:           limit,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.Note{}, nil
	}
	return items, nil
}

func (h NotesHandler) ListNoteLinks(ctx context.Context, projectID, noteID string) ([]projectstate.CrossLink, error) {
	if h.CrossLinks == nil || strings.TrimSpace(noteID) == "" {
		return []projectstate.CrossLink{}, nil
	}
	items, err := h.CrossLinks.ListLinksForEntity(ctx, projectID, projectstate.LinkNote, strings.TrimSpace(noteID))
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.CrossLink{}, nil
	}
	return items, nil
}

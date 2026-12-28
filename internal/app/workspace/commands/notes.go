package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

// CreateNoteCommand creates a project-wide or thread-scoped Markdown note.
type CreateNoteCommand struct {
	ProjectID string
	ThreadID  string
	Slug      string
	Title     string
	Content   string
	Pinned    bool
}

// UpdateNoteCommand updates an existing Markdown note with optimistic locking.
type UpdateNoteCommand struct {
	ProjectID       string
	NoteID          string
	Title           string
	Content         string
	Pinned          bool
	ExpectedVersion int64
}

// ArchiveNoteCommand archives a Markdown note in Turso.
type ArchiveNoteCommand struct {
	ProjectID       string
	NoteID          string
	ExpectedVersion int64
}

// AddNoteLinkCommand attaches a cross-link from a note to a file, thread, PR, or issue.
type AddNoteLinkCommand struct {
	ProjectID string
	NoteID    string
	ToKind    projectstate.LinkEntityKind
	ToID      string
	Relation  string
}

// RemoveNoteLinkCommand removes a cross-link by ID within a project.
type RemoveNoteLinkCommand struct {
	ProjectID string
	LinkID    string
}

// NotesHandler owns all write commands for project and thread Markdown notes.
type NotesHandler struct {
	Notes        projectstate.NoteStore
	CrossLinks   projectstate.CrossLinkStore
	StateService projectstatesvc.Service
	Now          func() time.Time
	PublishLive  func(kind string, payload any)
}

func (h NotesHandler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

func (h NotesHandler) emit(kind string, payload any) {
	if h.PublishLive != nil {
		h.PublishLive(kind, payload)
	}
}

func (h NotesHandler) CreateNote(ctx context.Context, cmd CreateNoteCommand) (projectstate.Note, error) {
	slug := strings.TrimSpace(cmd.Slug)
	if slug == "" {
		slug = slugifyNoteTitle(cmd.Title, h.now())
	}
	res, err := h.StateService.CreateNote(ctx, projectstatesvc.CreateNoteRequest{
		ProjectID: cmd.ProjectID,
		ThreadID:  cmd.ThreadID,
		Slug:      slug,
		Title:     cmd.Title,
		Content:   cmd.Content,
		Pinned:    cmd.Pinned,
		Actor:     projectstate.ActorHuman,
		ActorID:   "human",
		Now:       h.now(),
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	if res.Decision.Kind != projectstate.NoteWriteAllowed {
		return projectstate.Note{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.note_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"note_id":    res.Note.ID,
	})
	return res.Note, nil
}

func (h NotesHandler) UpdateNote(ctx context.Context, cmd UpdateNoteCommand) (projectstate.Note, error) {
	if h.Notes == nil {
		return projectstate.Note{}, projectstate.ErrNotFound
	}
	existing, err := h.Notes.GetByID(ctx, cmd.ProjectID, cmd.NoteID)
	if err != nil {
		return projectstate.Note{}, err
	}
	expectedVer := cmd.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	res, err := h.StateService.UpdateNote(ctx, projectstatesvc.UpdateNoteRequest{
		ID:              cmd.NoteID,
		ProjectID:       cmd.ProjectID,
		ThreadID:        existing.ThreadID,
		Slug:            existing.Slug,
		Title:           cmd.Title,
		Content:         cmd.Content,
		Pinned:          cmd.Pinned,
		ArchivedAt:      existing.ArchivedAt,
		Actor:           projectstate.ActorHuman,
		ActorID:         "human",
		ExpectedVersion: expectedVer,
		Now:             h.now(),
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	switch res.Decision.Kind {
	case projectstate.NoteWriteAllowed:
	case projectstate.NoteWriteVersionConflict:
		return projectstate.Note{}, fmt.Errorf("%w: %s", projectstate.ErrVersionConflict, res.Decision.Reason)
	default:
		return projectstate.Note{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.note_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"note_id":    res.Note.ID,
	})
	return res.Note, nil
}

func (h NotesHandler) ArchiveNote(ctx context.Context, cmd ArchiveNoteCommand) (projectstate.Note, error) {
	if h.Notes == nil {
		return projectstate.Note{}, projectstate.ErrNotFound
	}
	existing, err := h.Notes.GetByID(ctx, cmd.ProjectID, cmd.NoteID)
	if err != nil {
		return projectstate.Note{}, err
	}
	expectedVer := cmd.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	now := h.now()
	res, err := h.StateService.UpdateNote(ctx, projectstatesvc.UpdateNoteRequest{
		ID:              cmd.NoteID,
		ProjectID:       cmd.ProjectID,
		ThreadID:        existing.ThreadID,
		Slug:            existing.Slug,
		Title:           existing.Title,
		Content:         existing.Content,
		Pinned:          false,
		ArchivedAt:      &now,
		Actor:           projectstate.ActorHuman,
		ActorID:         "human",
		ExpectedVersion: expectedVer,
		Now:             now,
	})
	if err != nil {
		return projectstate.Note{}, err
	}
	if res.Decision.Kind != projectstate.NoteWriteAllowed {
		return projectstate.Note{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.note_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"note_id":    res.Note.ID,
		"archived":   true,
	})
	return res.Note, nil
}

func (h NotesHandler) AddNoteLink(ctx context.Context, cmd AddNoteLinkCommand) (projectstate.CrossLink, error) {
	rel := projectstate.LinkRelation(strings.TrimSpace(cmd.Relation))
	if rel == "" {
		rel = projectstate.LinkReferences
	}
	res, err := h.StateService.AddCrossLink(ctx, projectstatesvc.AddCrossLinkRequest{
		ProjectID:      cmd.ProjectID,
		FromKind:       projectstate.LinkNote,
		FromID:         strings.TrimSpace(cmd.NoteID),
		ToKind:         cmd.ToKind,
		ToID:           strings.TrimSpace(cmd.ToID),
		Relation:       rel,
		CreatedByActor: projectstate.ActorHuman,
		CreatedByID:    "human",
		CreatedAt:      h.now(),
	})
	if err != nil {
		return projectstate.CrossLink{}, err
	}
	if res.Decision.Kind != projectstate.CrossLinkAllowed {
		return projectstate.CrossLink{}, fmt.Errorf("%w: %s", projectstate.ErrInvalidRequest, res.Decision.Reason)
	}
	h.emit("workbench.note_updated", map[string]any{
		"project_id": cmd.ProjectID,
		"note_id":    cmd.NoteID,
	})
	return res.Link, nil
}

func (h NotesHandler) RemoveNoteLink(ctx context.Context, cmd RemoveNoteLinkCommand) error {
	if h.CrossLinks == nil {
		return fmt.Errorf("%w: cross-link store unavailable", projectstate.ErrInvalidRequest)
	}
	if err := h.CrossLinks.RemoveLink(ctx, cmd.ProjectID, strings.TrimSpace(cmd.LinkID)); err != nil {
		return err
	}
	h.emit("workbench.note_updated", map[string]any{
		"project_id": cmd.ProjectID,
	})
	return nil
}

func slugifyNoteTitle(title string, now time.Time) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return fmt.Sprintf("note-%d", now.Unix())
	}
	return slug
}

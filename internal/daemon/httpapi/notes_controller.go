package httpapi

import (
	"net/http"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/workspace/commands"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
)

type createNoteBodyDTO struct {
	ThreadID string `json:"thread_id" validate:"omitempty,max=256"`
	Slug     string `json:"slug" validate:"omitempty,max=256"`
	Title    string `json:"title" validate:"required,min=1,max=4096"`
	Content  string `json:"content" validate:"max=131072"`
	Pinned   bool   `json:"pinned"`
}

type updateNoteBodyDTO struct {
	Title           string `json:"title" validate:"required,min=1,max=4096"`
	Content         string `json:"content" validate:"max=131072"`
	Pinned          bool   `json:"pinned"`
	ExpectedVersion int64  `json:"expected_version" validate:"gte=0"`
}

// notesQueryController handles strictly read-only Markdown note queries.
type notesQueryController struct {
	server *Server
}

// notesCommandController handles state-mutating Markdown note commands.
type notesCommandController struct {
	server *Server
}

func registerNoteControllers(s *Server, mux *http.ServeMux) {
	q := notesQueryController{server: s}
	cmd := notesCommandController{server: s}

	mux.Handle("GET /api/v1/projects/{projectId}/notes", s.requireBearer(http.HandlerFunc(q.listNotes)))
	mux.Handle("POST /api/v1/projects/{projectId}/notes", s.requireBearer(http.HandlerFunc(cmd.createNote)))
	mux.Handle("PUT /api/v1/projects/{projectId}/notes/{noteId}", s.requireBearer(http.HandlerFunc(cmd.updateNote)))
}

func (c notesQueryController) listNotes(w http.ResponseWriter, r *http.Request) {
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return
	}
	items, err := wb.Queries.Notes.ListNotes(r.Context(), queries.ListNotesQuery{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  strings.TrimSpace(r.URL.Query().Get("thread_id")),
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": items})
}

func (c notesCommandController) requireWritable(w http.ResponseWriter) *commands.NotesHandler {
	if c.server.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	wb := c.server.service.Workbench()
	if wb == nil {
		writeError(w, http.StatusServiceUnavailable, "workbench_unavailable", appdaemon.ErrWorkbenchUnavailable.Error())
		return nil
	}
	return &wb.Commands.Notes
}

func (c notesCommandController) createNote(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body createNoteBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	created, err := h.CreateNote(r.Context(), commands.CreateNoteCommand{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  body.ThreadID,
		Slug:      body.Slug,
		Title:     body.Title,
		Content:   body.Content,
		Pinned:    body.Pinned,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (c notesCommandController) updateNote(w http.ResponseWriter, r *http.Request) {
	h := c.requireWritable(w)
	if h == nil {
		return
	}
	var body updateNoteBodyDTO
	if err := decodeAndValidateJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	updated, err := h.UpdateNote(r.Context(), commands.UpdateNoteCommand{
		ProjectID:       r.PathValue("projectId"),
		NoteID:          r.PathValue("noteId"),
		Title:           body.Title,
		Content:         body.Content,
		Pinned:          body.Pinned,
		ExpectedVersion: body.ExpectedVersion,
	})
	if err != nil {
		writeProjectStateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/pminfra"
)

// registerPMControllers registers strictly separated CQRS query and command
// controllers for Conduit's official PM providers and unified Story Viewer (CON-18).
func registerPMControllers(s *Server, mux *http.ServeMux) {
	(pmQueryController{server: s}).register(mux)
	(pmCommandController{server: s}).register(mux)
}

type pmQueryController struct{ server *Server }

func (c pmQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/pm/providers", c.server.requireBearer(http.HandlerFunc(c.listProviders)))
	mux.Handle("GET /api/v1/pm/stories", c.server.requireBearer(http.HandlerFunc(c.listStories)))
	mux.Handle("GET /api/v1/pm/story", c.server.requireBearer(http.HandlerFunc(c.getStory)))
}

func (c pmQueryController) listProviders(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	providers, err := svc.ListProviders(r.Context())
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": providers})
}

func (c pmQueryController) listStories(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	res, err := svc.ListStories(r.Context(), apppm.ListStoriesQuery{
		ProjectID:  strings.TrimSpace(q.Get("project_id")),
		Provider:   strings.TrimSpace(q.Get("provider")),
		Team:       strings.TrimSpace(q.Get("team")),
		ProjectKey: strings.TrimSpace(q.Get("project_key")),
		Status:     strings.TrimSpace(q.Get("status")),
		Query:      strings.TrimSpace(q.Get("q")),
		Limit:      limit,
	})
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c pmQueryController) getStory(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	q := r.URL.Query()
	detail, err := svc.GetStoryDetail(r.Context(), apppm.GetStoryQuery{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		Provider:  strings.TrimSpace(q.Get("provider")),
		StoryID:   strings.TrimSpace(q.Get("story_id")),
	})
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

type pmCommandController struct{ server *Server }

func (c pmCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/pm/story/comments", c.server.requireBearer(http.HandlerFunc(c.addComment)))
	mux.Handle("POST /api/v1/pm/story/transition", c.server.requireBearer(http.HandlerFunc(c.transitionStory)))
	mux.Handle("POST /api/v1/pm/story/tasks/toggle", c.server.requireBearer(http.HandlerFunc(c.toggleSpecTask)))
}

type addPMCommentCommand struct {
	ProjectID string `json:"project_id" validate:"omitempty,max=128"`
	Provider  string `json:"provider" validate:"required,max=64"`
	StoryID   string `json:"story_id" validate:"required,max=512"`
	Body      string `json:"body" validate:"required,max=16384"`
}

func (c pmCommandController) addComment(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	var cmd addPMCommentCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	cmt, err := svc.AddComment(r.Context(), apppm.AddCommentRequest{
		ProjectID: cmd.ProjectID,
		Provider:  cmd.Provider,
		StoryID:   cmd.StoryID,
		Body:      cmd.Body,
	})
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, cmt)
}

type transitionPMStoryCommand struct {
	ProjectID string `json:"project_id" validate:"omitempty,max=128"`
	Provider  string `json:"provider" validate:"required,max=64"`
	StoryID   string `json:"story_id" validate:"required,max=512"`
	Status    string `json:"status" validate:"required,max=128"`
}

func (c pmCommandController) transitionStory(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	var cmd transitionPMStoryCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	story, err := svc.TransitionStory(r.Context(), apppm.TransitionStoryRequest{
		ProjectID: cmd.ProjectID,
		Provider:  cmd.Provider,
		StoryID:   cmd.StoryID,
		Status:    cmd.Status,
	})
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, story)
}

type toggleSpecTaskCommand struct {
	ProjectID string `json:"project_id" validate:"required,max=128"`
	StoryID   string `json:"story_id" validate:"required,max=512"`
	TaskIndex int    `json:"task_index" validate:"min=0,max=1000"`
	Done      bool   `json:"done"`
}

func (c pmCommandController) toggleSpecTask(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PM()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pm_unavailable", appdaemon.ErrPMUnavailable.Error())
		return
	}
	var cmd toggleSpecTaskCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	detail, err := svc.ToggleSpecTask(r.Context(), apppm.ToggleSpecTaskRequest{
		ProjectID: cmd.ProjectID,
		StoryID:   cmd.StoryID,
		TaskIndex: cmd.TaskIndex,
		Done:      cmd.Done,
	})
	if err != nil {
		writePMError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func writePMError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pminfra.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.Is(err, apppm.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, apppm.ErrProviderNotFound):
		writeError(w, http.StatusNotFound, "provider_not_found", err.Error())
	case errors.Is(err, apppm.ErrUnsupportedAction):
		writeError(w, http.StatusBadRequest, "unsupported_action", err.Error())
	default:
		writeError(w, http.StatusBadGateway, "pm_provider_error", err.Error())
	}
}

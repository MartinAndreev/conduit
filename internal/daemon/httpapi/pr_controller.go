package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	apppr "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// registerPullRequestControllers registers strictly separated CQRS query and
// command controllers for GitHub & GitLab PR/MR monitoring and actions (CON-17).
func registerPullRequestControllers(s *Server, mux *http.ServeMux) {
	(prQueryController{server: s}).register(mux)
	(prCommandController{server: s}).register(mux)
}

type prQueryController struct{ server *Server }

func (c prQueryController) register(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/projects/{projectId}/pr-monitor", c.server.requireBearer(http.HandlerFunc(c.getMonitor)))
	mux.Handle("GET /api/v1/projects/{projectId}/pull-requests/{number}/detail", c.server.requireBearer(http.HandlerFunc(c.getDetail)))
}

func (c prQueryController) getMonitor(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PullRequests()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pull_requests_unavailable", appdaemon.ErrPullRequestsUnavailable.Error())
		return
	}
	q := r.URL.Query()
	view, err := svc.GetMonitorView(r.Context(), apppr.MonitorQuery{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		ThreadID:   strings.TrimSpace(q.Get("thread_id")),
		WorktreeID: strings.TrimSpace(q.Get("worktree_id")),
		Branch:     strings.TrimSpace(q.Get("branch")),
		State:      strings.TrimSpace(q.Get("state")),
	})
	if err != nil {
		writePRError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (c prQueryController) getDetail(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PullRequests()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pull_requests_unavailable", appdaemon.ErrPullRequestsUnavailable.Error())
		return
	}
	num, err := strconv.Atoi(strings.TrimSpace(r.PathValue("number")))
	if err != nil || num <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "pull request number must be a positive integer")
		return
	}
	q := r.URL.Query()
	detail, err := svc.GetPullRequestDetail(
		r.Context(),
		strings.TrimSpace(r.PathValue("projectId")),
		num,
		strings.TrimSpace(q.Get("thread_id")),
		strings.TrimSpace(q.Get("worktree_id")),
	)
	if err != nil {
		writePRError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

type prCommandController struct{ server *Server }

func (c prCommandController) register(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/projects/{projectId}/pull-requests", c.server.requireBearer(http.HandlerFunc(c.createOrUpdate)))
	mux.Handle("POST /api/v1/projects/{projectId}/pull-requests/{number}/comments", c.server.requireBearer(http.HandlerFunc(c.replyComment)))
	mux.Handle("POST /api/v1/projects/{projectId}/pull-requests/{number}/merge", c.server.requireBearer(http.HandlerFunc(c.mergeHumanOnly)))
}

type createOrUpdatePRCommand struct {
	ThreadID   string `json:"thread_id" validate:"omitempty,max=256"`
	WorktreeID string `json:"worktree_id" validate:"omitempty,max=256"`
	Number     int    `json:"number" validate:"omitempty,min=1"`
	Title      string `json:"title" validate:"omitempty,max=512"`
	Body       string `json:"body" validate:"omitempty,max=65536"`
	HeadBranch string `json:"head_branch" validate:"omitempty,max=256"`
	BaseBranch string `json:"base_branch" validate:"omitempty,max=256"`
	Draft      bool   `json:"draft"`
}

func (c prCommandController) createOrUpdate(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PullRequests()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pull_requests_unavailable", appdaemon.ErrPullRequestsUnavailable.Error())
		return
	}
	var cmd createOrUpdatePRCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	detail, err := svc.CreateOrUpdatePullRequest(r.Context(), apppr.CreateOrUpdatePRRequest{
		ProjectID:  strings.TrimSpace(r.PathValue("projectId")),
		ThreadID:   cmd.ThreadID,
		WorktreeID: cmd.WorktreeID,
		Number:     cmd.Number,
		Title:      cmd.Title,
		Body:       cmd.Body,
		HeadBranch: cmd.HeadBranch,
		BaseBranch: cmd.BaseBranch,
		Draft:      cmd.Draft,
	})
	if err != nil {
		writePRError(w, err)
		return
	}
	status := http.StatusCreated
	if cmd.Number > 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, detail)
}

type replyPRCommentCommand struct {
	ThreadID  string `json:"thread_id" validate:"omitempty,max=256"`
	CommentID string `json:"comment_id" validate:"omitempty,max=128"`
	Body      string `json:"body" validate:"required,max=32768"`
}

func (c prCommandController) replyComment(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PullRequests()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pull_requests_unavailable", appdaemon.ErrPullRequestsUnavailable.Error())
		return
	}
	num, err := strconv.Atoi(strings.TrimSpace(r.PathValue("number")))
	if err != nil || num <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "pull request number must be a positive integer")
		return
	}
	var cmd replyPRCommentCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	comment, err := svc.ReplyComment(r.Context(), apppr.ReplyCommentRequest{
		ProjectID: strings.TrimSpace(r.PathValue("projectId")),
		ThreadID:  cmd.ThreadID,
		Number:    num,
		CommentID: cmd.CommentID,
		Body:      cmd.Body,
	})
	if err != nil {
		writePRError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

type mergePRCommand struct {
	ThreadID     string `json:"thread_id" validate:"omitempty,max=256"`
	WorktreeID   string `json:"worktree_id" validate:"omitempty,max=256"`
	Method       string `json:"method" validate:"omitempty,oneof=merge squash rebase"`
	CommitTitle  string `json:"commit_title" validate:"omitempty,max=512"`
	ConfirmHuman bool   `json:"confirm_human"`
}

// mergeHumanOnly strictly enforces Spec 020's human-only Merge boundary at the
// HTTP edge: requires BOTH header `X-Conduit-Actor: human` AND `confirm_human: true`.
func (c prCommandController) mergeHumanOnly(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.PullRequests()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "pull_requests_unavailable", appdaemon.ErrPullRequestsUnavailable.Error())
		return
	}
	num, err := strconv.Atoi(strings.TrimSpace(r.PathValue("number")))
	if err != nil || num <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "pull request number must be a positive integer")
		return
	}
	var cmd mergePRCommand
	if err := decodeAndValidateJSONBody(r, &cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	actorHeader := plugins.ActorType(strings.ToLower(strings.TrimSpace(r.Header.Get("X-Conduit-Actor"))))
	if actorHeader != plugins.ActorHuman || !cmd.ConfirmHuman {
		writeError(w, http.StatusForbidden, "human_merge_required", plugins.ErrHumanMergeRequired.Error())
		return
	}

	res, err := svc.HumanMergePullRequest(r.Context(), apppr.HumanMergeRequest{
		ProjectID:    strings.TrimSpace(r.PathValue("projectId")),
		ThreadID:     cmd.ThreadID,
		WorktreeID:   cmd.WorktreeID,
		Number:       num,
		Method:       cmd.Method,
		CommitTitle:  cmd.CommitTitle,
		Actor:        actorHeader,
		ActorID:      "human-ui",
		ConfirmHuman: cmd.ConfirmHuman,
	})
	if err != nil {
		writePRError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writePRError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugins.ErrHumanMergeRequired):
		writeError(w, http.StatusForbidden, "human_merge_required", err.Error())
	case errors.Is(err, apppr.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, apppr.ErrRemoteNotDetected):
		writeError(w, http.StatusBadRequest, "remote_not_detected", err.Error())
	case errors.Is(err, apppr.ErrProviderNotReady):
		writeError(w, http.StatusServiceUnavailable, "provider_unavailable", err.Error())
	default:
		writeError(w, http.StatusBadGateway, "git_host_error", err.Error())
	}
}

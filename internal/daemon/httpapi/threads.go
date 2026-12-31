package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

func (s *Server) registerThreadRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/projects/{projectId}/threads", s.requireBearer(http.HandlerFunc(s.handleListThreads)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads", s.requireBearer(http.HandlerFunc(s.handleCreateThread)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}", s.requireBearer(http.HandlerFunc(s.handleGetThread)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/promote", s.requireBearer(http.HandlerFunc(s.handlePromoteThread)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/archive", s.requireBearer(http.HandlerFunc(s.handleArchiveThread)))

	mux.Handle("GET /api/v1/projects/{projectId}/worktrees", s.requireBearer(http.HandlerFunc(s.handleListProjectWorktrees)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/worktrees", s.requireBearer(http.HandlerFunc(s.handleListThreadWorktrees)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/worktrees", s.requireBearer(http.HandlerFunc(s.handleCreateWorktree)))
	mux.Handle("POST /api/v1/projects/{projectId}/worktrees/{worktreeId}/merge-back", s.requireBearer(http.HandlerFunc(s.handleMergeBackWorktree)))
	mux.Handle("DELETE /api/v1/projects/{projectId}/worktrees/{worktreeId}", s.requireBearer(http.HandlerFunc(s.handleDeleteWorktree)))
	mux.Handle("POST /api/v1/projects/{projectId}/worktrees/reconcile", s.requireBearer(http.HandlerFunc(s.handleReconcileWorktrees)))
}

func (s *Server) requireThreadsService(w http.ResponseWriter, mutation bool) appdaemon.ThreadsService {
	if mutation && s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	t := s.service.Threads()
	if t == nil {
		writeError(w, http.StatusServiceUnavailable, "threads_unavailable", appdaemon.ErrThreadsUnavailable.Error())
		return nil
	}
	return t
}

func (s *Server) handleListThreads(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, false)
	if t == nil {
		return
	}
	q := r.URL.Query()
	filter := domainthreads.ThreadFilter{
		ProjectID: r.PathValue("projectId"),
		Kind:      domainthreads.ThreadKind(strings.TrimSpace(q.Get("kind"))),
		Status:    domainthreads.ThreadStatus(strings.TrimSpace(q.Get("status"))),
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	items, err := t.ListThreads(r.Context(), filter)
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": items})
}

func (s *Server) handleCreateThread(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	var req appthreads.CreateThreadRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req.ProjectID = r.PathValue("projectId")
	detail, err := t.CreateThread(r.Context(), req)
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleGetThread(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, false)
	if t == nil {
		return
	}
	detail, err := t.GetThread(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handlePromoteThread(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	var req appthreads.PromoteThreadRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	req.ProjectID = r.PathValue("projectId")
	req.ThreadID = r.PathValue("threadId")
	res, err := t.PromoteThread(r.Context(), req)
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleArchiveThread(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	th, err := t.ArchiveThread(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (s *Server) handleListProjectWorktrees(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, false)
	if t == nil {
		return
	}
	items, err := t.ListThreadWorktrees(r.Context(), r.PathValue("projectId"), strings.TrimSpace(r.URL.Query().Get("thread_id")))
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"worktrees": items})
}

func (s *Server) handleListThreadWorktrees(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, false)
	if t == nil {
		return
	}
	items, err := t.ListThreadWorktrees(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"))
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"worktrees": items})
}

type createWorktreeHTTPRequest struct {
	Role             projectstate.WorktreeRole `json:"role"`
	BaseBranch       string                    `json:"base_branch,omitempty"`
	BotID            string                    `json:"bot_id,omitempty"`
	ChildSlug        string                    `json:"child_slug,omitempty"`
	RepoRootOverride string                    `json:"repo_root_override,omitempty"`
}

func (s *Server) handleCreateWorktree(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	var req createWorktreeHTTPRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	pid := r.PathValue("projectId")
	tid := r.PathValue("threadId")
	if req.Role == "" || req.Role == projectstate.WorktreeIntegration {
		view, err := t.EnsureIntegrationWorktree(r.Context(), appthreads.EnsureIntegrationWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         tid,
			BaseBranch:       req.BaseBranch,
			RepoRootOverride: req.RepoRootOverride,
		})
		if err != nil {
			writeThreadsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, view)
		return
	}
	if req.Role == projectstate.WorktreeChild {
		view, err := t.CreateChildWorktree(r.Context(), appthreads.CreateChildWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         tid,
			BotID:            req.BotID,
			ChildSlug:        req.ChildSlug,
			RepoRootOverride: req.RepoRootOverride,
		})
		if err != nil {
			writeThreadsError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, view)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", "role must be integration or child")
}

func (s *Server) handleMergeBackWorktree(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	var req appthreads.MergeBackRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	req.ProjectID = r.PathValue("projectId")
	req.ChildWorktreeID = r.PathValue("worktreeId")
	res, err := t.MergeBackChildWorktree(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainthreads.ErrMergeBackConflict) {
			writeJSON(w, http.StatusConflict, res)
			return
		}
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteWorktree(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	q := r.URL.Query()
	req := appthreads.DeleteWorktreeRequest{
		ProjectID:      r.PathValue("projectId"),
		WorktreeID:     r.PathValue("worktreeId"),
		HumanConfirmed: parseBoolQuery(q.Get("confirm_dirty")) || parseBoolQuery(q.Get("human_confirmed")),
		DeleteBranch:   parseBoolQuery(q.Get("delete_branch")),
	}
	res, err := t.DeleteWorktree(r.Context(), req)
	if err != nil {
		if errors.Is(err, domainthreads.ErrDeletionRequiresConfirm) {
			writeJSON(w, http.StatusConflict, res)
			return
		}
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReconcileWorktrees(w http.ResponseWriter, r *http.Request) {
	t := s.requireThreadsService(w, true)
	if t == nil {
		return
	}
	report, err := t.ReconcileProjectWorktrees(r.Context(), r.PathValue("projectId"), "")
	if err != nil {
		writeThreadsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func parseBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func writeThreadsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainthreads.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domainthreads.ErrNotFound), errors.Is(err, projectstate.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainthreads.ErrDuplicateSlug):
		writeError(w, http.StatusConflict, "duplicate_slug", err.Error())
	case errors.Is(err, domainthreads.ErrTaskAlreadyLinked):
		writeError(w, http.StatusConflict, "task_already_linked", err.Error())
	case errors.Is(err, domainthreads.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, domainthreads.ErrMergeBackConflict):
		writeError(w, http.StatusConflict, "merge_back_conflict", err.Error())
	case errors.Is(err, domainthreads.ErrMergeBackBlocked):
		writeError(w, http.StatusConflict, "merge_back_blocked", err.Error())
	case errors.Is(err, domainthreads.ErrDeletionRequiresConfirm):
		writeError(w, http.StatusConflict, "confirmation_required", err.Error())
	case errors.Is(err, domainthreads.ErrDeletionBlocked), errors.Is(err, projectstate.ErrWorktreeHasChildren):
		writeError(w, http.StatusConflict, "deletion_blocked", err.Error())
	case errors.Is(err, domainthreads.ErrWorktreeFencingFailed):
		writeError(w, http.StatusConflict, "fencing_failed", err.Error())
	case errors.Is(err, domainthreads.ErrWorktreeAllocationBlocked), errors.Is(err, domainthreads.ErrWorktreeUnavailable):
		writeError(w, http.StatusConflict, "worktree_unavailable", err.Error())
	case errors.Is(err, domainthreads.ErrPRMergeForbidden):
		writeError(w, http.StatusForbidden, "pr_merge_forbidden", err.Error())
	case errors.Is(err, domainthreads.ErrProjectPathNotFound), errors.Is(err, domainthreads.ErrNotGitRepository),
		errors.Is(err, domainthreads.ErrRepositoryHasNoCommits), errors.Is(err, domainthreads.ErrGitFailed):
		writeError(w, http.StatusUnprocessableEntity, "invalid_repository", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "threads_error", err.Error())
	}
}

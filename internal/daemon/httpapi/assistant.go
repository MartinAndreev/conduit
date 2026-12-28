package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
)

func (s *Server) registerAssistantRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/v1/approvals", s.requireBearer(http.HandlerFunc(s.handleListApprovals)))
	mux.Handle("GET /api/v1/approvals/{approvalId}", s.requireBearer(http.HandlerFunc(s.handleGetApproval)))
	mux.Handle("POST /api/v1/approvals/{approvalId}/approve", s.requireBearer(http.HandlerFunc(s.handleApproveCard)))
	mux.Handle("POST /api/v1/approvals/{approvalId}/dismiss", s.requireBearer(http.HandlerFunc(s.handleDismissCard)))

	mux.Handle("GET /api/v1/notifications", s.requireBearer(http.HandlerFunc(s.handleListNotifications)))
	mux.Handle("POST /api/v1/notifications/{notificationId}/read", s.requireBearer(http.HandlerFunc(s.handleReadNotification)))
	mux.Handle("POST /api/v1/notifications/{notificationId}/dismiss", s.requireBearer(http.HandlerFunc(s.handleDismissNotification)))

	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/assistant/summary", s.requireBearer(http.HandlerFunc(s.handleAssistantSummary)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/assistant/ping", s.requireBearer(http.HandlerFunc(s.handleAssistantPing)))
	mux.Handle("GET /api/v1/projects/{projectId}/threads/{threadId}/deferred-tasks", s.requireBearer(http.HandlerFunc(s.handleListDeferredTasks)))
	mux.Handle("POST /api/v1/projects/{projectId}/threads/{threadId}/deferred-tasks", s.requireBearer(http.HandlerFunc(s.handleDeferTask)))
	mux.Handle("POST /api/v1/deferred-tasks/{taskId}/cancel", s.requireBearer(http.HandlerFunc(s.handleCancelDeferredTask)))
}

func (s *Server) requireApprovalsService(w http.ResponseWriter, mutation bool) appdaemon.ApprovalsService {
	if mutation && s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	a := s.service.Approvals()
	if a == nil {
		writeError(w, http.StatusServiceUnavailable, "approvals_unavailable", appdaemon.ErrApprovalsUnavailable.Error())
		return nil
	}
	return a
}

func (s *Server) requireAssistantService(w http.ResponseWriter, mutation bool) appdaemon.AssistantService {
	if mutation && s.service.State() != domain.StateRunning {
		writeError(w, http.StatusServiceUnavailable, "draining", domain.ErrDraining.Error())
		return nil
	}
	a := s.service.Assistant()
	if a == nil {
		writeError(w, http.StatusServiceUnavailable, "assistant_unavailable", appdaemon.ErrAssistantUnavailable.Error())
		return nil
	}
	return a
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, false)
	if a == nil {
		return
	}
	q := r.URL.Query()
	filter := domainapprovals.ApprovalFilter{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		ThreadID:  strings.TrimSpace(q.Get("thread_id")),
	}
	if rawStatus := strings.TrimSpace(q.Get("status")); rawStatus != "" {
		for _, part := range strings.Split(rawStatus, ",") {
			if st := domainapprovals.Status(strings.TrimSpace(part)); st != "" {
				filter.Statuses = append(filter.Statuses, st)
			}
		}
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	cards, err := a.ListApprovals(r.Context(), filter)
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": cards})
}

func (s *Server) handleGetApproval(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, false)
	if a == nil {
		return
	}
	card, err := a.GetApproval(r.Context(), r.PathValue("approvalId"))
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handleApproveCard(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, true)
	if a == nil {
		return
	}
	var req appapprovals.ApproveRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	req.ApprovalID = r.PathValue("approvalId")
	res, err := a.Approve(r.Context(), req)
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDismissCard(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, true)
	if a == nil {
		return
	}
	var req appapprovals.DismissRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	req.ApprovalID = r.PathValue("approvalId")
	res, err := a.Dismiss(r.Context(), req)
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, false)
	if a == nil {
		return
	}
	q := r.URL.Query()
	filter := domainapprovals.NotificationFilter{
		ProjectID:        strings.TrimSpace(q.Get("project_id")),
		ThreadID:         strings.TrimSpace(q.Get("thread_id")),
		UnreadOnly:       strings.EqualFold(strings.TrimSpace(q.Get("unread_only")), "true") || q.Get("unread_only") == "1",
		IncludeDismissed: strings.EqualFold(strings.TrimSpace(q.Get("include_dismissed")), "true") || q.Get("include_dismissed") == "1",
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	list, err := a.ListNotifications(r.Context(), filter)
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notifications": list})
}

func (s *Server) handleReadNotification(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, true)
	if a == nil {
		return
	}
	notif, err := a.MarkNotificationRead(r.Context(), r.PathValue("notificationId"))
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, notif)
}

func (s *Server) handleDismissNotification(w http.ResponseWriter, r *http.Request) {
	a := s.requireApprovalsService(w, true)
	if a == nil {
		return
	}
	notif, err := a.DismissNotification(r.Context(), r.PathValue("notificationId"))
	if err != nil {
		writeApprovalsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, notif)
}

func (s *Server) handleAssistantSummary(w http.ResponseWriter, r *http.Request) {
	a := s.requireAssistantService(w, false)
	if a == nil {
		return
	}
	limit := 0
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			limit = n
		}
	}
	res, err := a.SummarizeThread(r.Context(), r.PathValue("projectId"), r.PathValue("threadId"), limit)
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAssistantPing(w http.ResponseWriter, r *http.Request) {
	a := s.requireAssistantService(w, true)
	if a == nil {
		return
	}
	var body struct {
		TargetBot string `json:"target_bot"`
		Message   string `json:"message"`
		FromBotID string `json:"from_bot_id,omitempty"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	res, err := a.PingBot(r.Context(), appassistant.PingBotRequest{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
		FromBotID: body.FromBotID,
		TargetBot: body.TargetBot,
		Message:   body.Message,
	})
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListDeferredTasks(w http.ResponseWriter, r *http.Request) {
	a := s.requireAssistantService(w, false)
	if a == nil {
		return
	}
	q := r.URL.Query()
	filter := domainassistant.DeferredTaskFilter{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  r.PathValue("threadId"),
	}
	if rawStatus := strings.TrimSpace(q.Get("status")); rawStatus != "" {
		for _, part := range strings.Split(rawStatus, ",") {
			if st := domainassistant.TaskStatus(strings.TrimSpace(part)); st != "" {
				filter.Statuses = append(filter.Statuses, st)
			}
		}
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	tasks, err := a.ListDeferredTasks(r.Context(), filter)
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleDeferTask(w http.ResponseWriter, r *http.Request) {
	a := s.requireAssistantService(w, true)
	if a == nil {
		return
	}
	var req appassistant.DeferTaskRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	req.ProjectID = r.PathValue("projectId")
	req.ThreadID = r.PathValue("threadId")
	task, err := a.DeferTask(r.Context(), req)
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleCancelDeferredTask(w http.ResponseWriter, r *http.Request) {
	a := s.requireAssistantService(w, true)
	if a == nil {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	task, err := a.CancelDeferredTask(r.Context(), r.PathValue("taskId"), body.Reason)
	if err != nil {
		writeAssistantError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func writeApprovalsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainapprovals.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainapprovals.ErrForbiddenTool):
		writeError(w, http.StatusForbidden, "forbidden_tool", err.Error())
	case errors.Is(err, domainapprovals.ErrExpired):
		writeError(w, http.StatusGone, "approval_expired", err.Error())
	case errors.Is(err, domainapprovals.ErrConflict):
		writeError(w, http.StatusConflict, "approval_conflict", err.Error())
	case errors.Is(err, domainapprovals.ErrBindingMismatch):
		writeError(w, http.StatusConflict, "binding_mismatch", err.Error())
	case errors.Is(err, domainapprovals.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "approvals_error", err.Error())
	}
}

func writeAssistantError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainassistant.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domainassistant.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, domainassistant.ErrLimitReached):
		writeError(w, http.StatusTooManyRequests, "limit_reached", err.Error())
	case errors.Is(err, domainassistant.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domainchat.ErrPaused):
		writeError(w, http.StatusConflict, "chat_paused", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "assistant_error", err.Error())
	}
}

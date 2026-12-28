package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
)

func (c *Client) ListApprovals(ctx context.Context, filter domainapprovals.ApprovalFilter) ([]domainapprovals.ApprovalCard, error) {
	q := url.Values{}
	if filter.ProjectID != "" {
		q.Set("project_id", filter.ProjectID)
	}
	if filter.ThreadID != "" {
		q.Set("thread_id", filter.ThreadID)
	}
	if len(filter.Statuses) > 0 {
		parts := make([]string, len(filter.Statuses))
		for i, st := range filter.Statuses {
			parts[i] = string(st)
		}
		q.Set("status", strings.Join(parts, ","))
	}
	if filter.Limit > 0 {
		q.Set("limit", strconv.Itoa(filter.Limit))
	}
	path := "/api/v1/approvals"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Approvals []domainapprovals.ApprovalCard `json:"approvals"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Approvals, err
}

func (c *Client) GetApproval(ctx context.Context, approvalID string) (domainapprovals.ApprovalCard, error) {
	var out domainapprovals.ApprovalCard
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/approvals/"+url.PathEscape(approvalID), nil, &out)
	return out, err
}

func (c *Client) ApproveCard(ctx context.Context, req appapprovals.ApproveRequest) (appapprovals.ResolveResult, error) {
	var out appapprovals.ResolveResult
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/approvals/"+url.PathEscape(req.ApprovalID)+"/approve", req, &out)
	return out, err
}

func (c *Client) DismissCard(ctx context.Context, req appapprovals.DismissRequest) (appapprovals.ResolveResult, error) {
	var out appapprovals.ResolveResult
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/approvals/"+url.PathEscape(req.ApprovalID)+"/dismiss", req, &out)
	return out, err
}

func (c *Client) ListNotifications(ctx context.Context, filter domainapprovals.NotificationFilter) ([]domainapprovals.Notification, error) {
	q := url.Values{}
	if filter.ProjectID != "" {
		q.Set("project_id", filter.ProjectID)
	}
	if filter.ThreadID != "" {
		q.Set("thread_id", filter.ThreadID)
	}
	if filter.UnreadOnly {
		q.Set("unread_only", "true")
	}
	if filter.IncludeDismissed {
		q.Set("include_dismissed", "true")
	}
	if filter.Limit > 0 {
		q.Set("limit", strconv.Itoa(filter.Limit))
	}
	path := "/api/v1/notifications"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Notifications []domainapprovals.Notification `json:"notifications"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Notifications, err
}

func (c *Client) MarkNotificationRead(ctx context.Context, id string) (domainapprovals.Notification, error) {
	var out domainapprovals.Notification
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/notifications/"+url.PathEscape(id)+"/read", nil, &out)
	return out, err
}

func (c *Client) DismissNotification(ctx context.Context, id string) (domainapprovals.Notification, error) {
	var out domainapprovals.Notification
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/notifications/"+url.PathEscape(id)+"/dismiss", nil, &out)
	return out, err
}

func (c *Client) GetAssistantSummary(ctx context.Context, projectID, threadID string, limit int) (appassistant.SummarizeThreadResult, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/assistant/summary"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out appassistant.SummarizeThreadResult
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) PingBot(ctx context.Context, projectID, threadID, targetBot, message string) (appassistant.PingBotResult, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/assistant/ping"
	var out appassistant.PingBotResult
	err := c.doJSON(ctx, http.MethodPost, path, map[string]string{
		"target_bot": targetBot,
		"message":    message,
	}, &out)
	return out, err
}

func (c *Client) ListDeferredTasks(ctx context.Context, projectID, threadID string, statuses []domainassistant.TaskStatus) ([]domainassistant.DeferredTask, error) {
	q := url.Values{}
	if len(statuses) > 0 {
		parts := make([]string, len(statuses))
		for i, st := range statuses {
			parts[i] = string(st)
		}
		q.Set("status", strings.Join(parts, ","))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/deferred-tasks"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Tasks []domainassistant.DeferredTask `json:"tasks"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Tasks, err
}

func (c *Client) DeferTask(ctx context.Context, req appassistant.DeferTaskRequest) (domainassistant.DeferredTask, error) {
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/threads/" + url.PathEscape(req.ThreadID) + "/deferred-tasks"
	var out domainassistant.DeferredTask
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) CancelDeferredTask(ctx context.Context, taskID, reason string) (domainassistant.DeferredTask, error) {
	var out domainassistant.DeferredTask
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/deferred-tasks/"+url.PathEscape(taskID)+"/cancel", map[string]string{"reason": reason}, &out)
	return out, err
}

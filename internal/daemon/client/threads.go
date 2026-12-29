package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

func (c *Client) ListThreads(ctx context.Context, filter domainthreads.ThreadFilter) ([]domainthreads.Thread, error) {
	q := url.Values{}
	if filter.Kind != "" {
		q.Set("kind", string(filter.Kind))
	}
	if filter.Status != "" {
		q.Set("status", string(filter.Status))
	}
	if filter.Limit > 0 {
		q.Set("limit", strconv.Itoa(filter.Limit))
	}
	path := "/api/v1/projects/" + url.PathEscape(filter.ProjectID) + "/threads"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Threads []domainthreads.Thread `json:"threads"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Threads, err
}

func (c *Client) CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error) {
	var out appthreads.ThreadDetail
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/threads"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) GetThread(ctx context.Context, projectID, threadID string) (appthreads.ThreadDetail, error) {
	var out appthreads.ThreadDetail
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID)
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) PromoteThread(ctx context.Context, req appthreads.PromoteThreadRequest) (appthreads.PromoteThreadResult, error) {
	var out appthreads.PromoteThreadResult
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/threads/" + url.PathEscape(req.ThreadID) + "/promote"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) ArchiveThread(ctx context.Context, projectID, threadID string) (appthreads.ArchiveThreadResult, error) {
	var out appthreads.ArchiveThreadResult
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/archive"
	err := c.doJSON(ctx, http.MethodPost, path, map[string]any{}, &out)
	return out, err
}

func (c *Client) ListWorktrees(ctx context.Context, projectID, threadID string) ([]domainthreads.WorktreeView, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/worktrees"
	if threadID != "" {
		path = "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/worktrees"
	}
	var out struct {
		Worktrees []domainthreads.WorktreeView `json:"worktrees"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Worktrees, err
}

type CreateWorktreeRequest struct {
	ProjectID        string                    `json:"-"`
	ThreadID         string                    `json:"-"`
	Role             projectstate.WorktreeRole `json:"role"`
	BaseBranch       string                    `json:"base_branch,omitempty"`
	BotID            string                    `json:"bot_id,omitempty"`
	ChildSlug        string                    `json:"child_slug,omitempty"`
	RepoRootOverride string                    `json:"repo_root_override,omitempty"`
}

func (c *Client) CreateWorktree(ctx context.Context, req CreateWorktreeRequest) (domainthreads.WorktreeView, error) {
	var out domainthreads.WorktreeView
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/threads/" + url.PathEscape(req.ThreadID) + "/worktrees"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) MergeBackWorktree(ctx context.Context, req appthreads.MergeBackRequest) (appthreads.MergeBackResult, error) {
	var out appthreads.MergeBackResult
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/worktrees/" + url.PathEscape(req.ChildWorktreeID) + "/merge-back"
	err := c.doJSON(ctx, http.MethodPost, path, req, &out)
	return out, err
}

func (c *Client) DeleteWorktree(ctx context.Context, req appthreads.DeleteWorktreeRequest) (appthreads.DeleteWorktreeResult, error) {
	q := url.Values{}
	if req.HumanConfirmed {
		q.Set("confirm_dirty", "true")
	}
	if req.DeleteBranch {
		q.Set("delete_branch", "true")
	}
	path := "/api/v1/projects/" + url.PathEscape(req.ProjectID) + "/worktrees/" + url.PathEscape(req.WorktreeID)
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out appthreads.DeleteWorktreeResult
	err := c.doJSON(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

func (c *Client) ReconcileWorktrees(ctx context.Context, projectID string) (appthreads.ReconcileReport, error) {
	var out appthreads.ReconcileReport
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/worktrees/reconcile"
	err := c.doJSON(ctx, http.MethodPost, path, map[string]any{}, &out)
	return out, err
}

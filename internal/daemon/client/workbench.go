package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ListTodos reads durable thread TODO items from the daemon Workbench API.
func (c *Client) ListTodos(ctx context.Context, projectID, threadID string) ([]projectstate.Todo, error) {
	var out struct {
		Todos []projectstate.Todo `json:"todos"`
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/todos"
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Todos, err
}

// ListHandovers reads durable thread handover checkpoints from the daemon Workbench API.
func (c *Client) ListHandovers(ctx context.Context, projectID, threadID string, limit int) ([]projectstate.Handover, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/handovers"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	var out struct {
		Handovers []projectstate.Handover `json:"handovers"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Handovers, err
}

// ListCachedPullRequests reads cached PR/MR status records for a project or thread.
func (c *Client) ListCachedPullRequests(ctx context.Context, projectID, threadID string) ([]projectstate.PullRequestCache, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/pull-requests"
	if threadID != "" {
		path += "?thread_id=" + url.QueryEscape(threadID)
	}
	var out struct {
		PullRequests []projectstate.PullRequestCache `json:"pull_requests"`
	}
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.PullRequests, err
}

// ListVerifications reads verification evidence records (build/test/lint) for a thread.
func (c *Client) ListVerifications(ctx context.Context, projectID, threadID string) ([]projectstate.VerificationRun, error) {
	var out struct {
		Verifications []projectstate.VerificationRun `json:"verifications"`
	}
	path := "/api/v1/projects/" + url.PathEscape(projectID) + "/threads/" + url.PathEscape(threadID) + "/verifications"
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Verifications, err
}

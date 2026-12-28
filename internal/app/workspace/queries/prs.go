package queries

import (
	"context"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ListPullRequestsQuery lists cached PR/MR records for a project or thread.
type ListPullRequestsQuery struct {
	ProjectID string
	ThreadID  string
	Limit     int
}

// ListVerificationsQuery lists verification runs for a thread.
type ListVerificationsQuery struct {
	ProjectID string
	ThreadID  string
	Limit     int
}

// ListThreadLinksQuery lists directed cross-links connected to a thread.
type ListThreadLinksQuery struct {
	ProjectID string
	ThreadID  string
}

// PRsHandler serves read-only PR, verification evidence, and cross-link queries.
type PRsHandler struct {
	WorktreeCache projectstate.WorktreeCacheStore
	Verifications projectstate.VerificationStore
	CrossLinks    projectstate.CrossLinkStore
}

func (h PRsHandler) ListPullRequests(ctx context.Context, q ListPullRequestsQuery) ([]projectstate.PullRequestCache, error) {
	if h.WorktreeCache == nil {
		return []projectstate.PullRequestCache{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	items, err := h.WorktreeCache.ListPullRequests(ctx, projectstate.PRFilter{
		ProjectID: q.ProjectID,
		ThreadID:  strings.TrimSpace(q.ThreadID),
		Limit:     limit,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.PullRequestCache{}, nil
	}
	return items, nil
}

func (h PRsHandler) ListVerifications(ctx context.Context, q ListVerificationsQuery) ([]projectstate.VerificationRun, error) {
	if h.Verifications == nil {
		return []projectstate.VerificationRun{}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 30
	}
	items, err := h.Verifications.List(ctx, projectstate.VerificationFilter{
		ProjectID: q.ProjectID,
		ThreadID:  strings.TrimSpace(q.ThreadID),
		Limit:     limit,
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.VerificationRun{}, nil
	}
	return items, nil
}

func (h PRsHandler) ListThreadLinks(ctx context.Context, q ListThreadLinksQuery) ([]projectstate.CrossLink, error) {
	if h.CrossLinks == nil {
		return []projectstate.CrossLink{}, nil
	}
	items, err := h.CrossLinks.ListLinksForEntity(ctx, q.ProjectID, projectstate.LinkThread, q.ThreadID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []projectstate.CrossLink{}, nil
	}
	return items, nil
}

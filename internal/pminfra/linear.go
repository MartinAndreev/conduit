package pminfra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

const defaultLinearEndpoint = "https://api.linear.app/graphql"

// LinearOptions configures the official Linear GraphQL PMProvider adapter.
type LinearOptions struct {
	Endpoint     string
	HTTPClient   *http.Client
	ResolveToken func(ctx context.Context) (string, error)
	RateLimiter  *RateLimiter
	CacheTTL     time.Duration
	Now          func() time.Time
}

// LinearProvider implements plugins.PMProvider against the official Linear
// GraphQL API using tokens resolved exclusively from OS Keychain.
type LinearProvider struct {
	endpoint     string
	client       *http.Client
	resolveToken func(ctx context.Context) (string, error)
	limiter      *RateLimiter
	listCache    *ttlCache[[]plugins.Story]
}

var (
	_ plugins.PMProvider = (*LinearProvider)(nil)
	_ RateLimitInspector = (*LinearProvider)(nil)
)

// NewLinearProvider constructs a Linear PMProvider with rate-limit and cache guards.
func NewLinearProvider(opts LinearOptions) *LinearProvider {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = defaultLinearEndpoint
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	limiter := opts.RateLimiter
	if limiter == nil {
		limiter = NewRateLimiter(RateLimiterConfig{
			Provider:    "linear",
			WindowLimit: 60,
			Window:      time.Minute,
			Now:         opts.Now,
		})
	}
	return &LinearProvider{
		endpoint:     endpoint,
		client:       client,
		resolveToken: opts.ResolveToken,
		limiter:      limiter,
		listCache:    newTTLCache[[]plugins.Story](opts.CacheTTL, opts.Now),
	}
}

// RateLimitStatus reports current Linear quota and cooldown state.
func (p *LinearProvider) RateLimitStatus() RateLimitSnapshot {
	return p.limiter.Snapshot()
}

func (p *LinearProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	healthy := false
	if p.resolveToken != nil {
		if tok, err := p.resolveToken(ctx); err == nil && strings.TrimSpace(tok) != "" {
			healthy = true
		}
	}
	return plugins.ProviderInfo{
		PluginID:     "conduit.linear",
		ProviderName: "linear",
		Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
		Version:      "1.0.0",
		Healthy:      healthy,
	}, nil
}

func (p *LinearProvider) ListStories(ctx context.Context, filter plugins.StoryFilter) ([]plugins.Story, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	cacheKey := fmt.Sprintf("list|%s|%s|%s|%s|%d", filter.ProjectKey, filter.Team, filter.Status, filter.Query, limit)
	if cached, ok := p.listCache.Get(cacheKey); ok {
		out := make([]plugins.Story, len(cached))
		copy(out, cached)
		return out, nil
	}

	gqlFilter := map[string]any{}
	if team := strings.TrimSpace(filter.Team); team != "" {
		gqlFilter["team"] = map[string]any{"key": map[string]any{"eqIgnoreCase": team}}
	}
	if proj := strings.TrimSpace(filter.ProjectKey); proj != "" {
		gqlFilter["project"] = map[string]any{"name": map[string]any{"containsIgnoreCase": proj}}
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		gqlFilter["state"] = map[string]any{"name": map[string]any{"containsIgnoreCase": status}}
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		gqlFilter["title"] = map[string]any{"containsIgnoreCase": q}
	}

	const query = `
query ConduitListIssues($first: Int!, $filter: IssueFilter) {
  issues(first: $first, filter: $filter, orderBy: updatedAt) {
    nodes {
      id
      identifier
      title
      description
      priority
      url
      updatedAt
      state { id name type }
      team { id key name }
      assignee { name email }
      labels { nodes { name } }
    }
  }
}`
	vars := map[string]any{"first": limit}
	if len(gqlFilter) > 0 {
		vars["filter"] = gqlFilter
	}

	var resp struct {
		Issues struct {
			Nodes []linearIssueNode `json:"nodes"`
		} `json:"issues"`
	}
	if err := p.doGraphQL(ctx, query, vars, &resp); err != nil {
		return nil, err
	}

	stories := make([]plugins.Story, 0, len(resp.Issues.Nodes))
	for _, node := range resp.Issues.Nodes {
		stories = append(stories, node.toStory())
	}
	p.listCache.Set(cacheKey, stories)
	return stories, nil
}

func (p *LinearProvider) GetStory(ctx context.Context, storyID string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return plugins.Story{}, errors.New("linear story_id is required")
	}
	const query = `
query ConduitGetIssue($id: String!) {
  issue(id: $id) {
    id
    identifier
    title
    description
    priority
    url
    updatedAt
    state { id name type }
    team { id key name }
    assignee { name email }
    labels { nodes { name } }
  }
}`
	var resp struct {
		Issue *linearIssueNode `json:"issue"`
	}
	if err := p.doGraphQL(ctx, query, map[string]any{"id": id}, &resp); err != nil {
		return plugins.Story{}, err
	}
	if resp.Issue == nil {
		return plugins.Story{}, fmt.Errorf("linear story %q not found", id)
	}
	return resp.Issue.toStory(), nil
}

func (p *LinearProvider) ListComments(ctx context.Context, storyID string) ([]plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return nil, errors.New("linear story_id is required")
	}
	const query = `
query ConduitListIssueComments($id: String!) {
  issue(id: $id) {
    id
    comments(first: 100) {
      nodes {
        id
        body
        createdAt
        url
        user { name email }
      }
    }
  }
}`
	var resp struct {
		Issue *struct {
			ID       string `json:"id"`
			Comments struct {
				Nodes []struct {
					ID        string    `json:"id"`
					Body      string    `json:"body"`
					CreatedAt time.Time `json:"createdAt"`
					URL       string    `json:"url"`
					User      *struct {
						Name  string `json:"name"`
						Email string `json:"email"`
					} `json:"user"`
				} `json:"nodes"`
			} `json:"comments"`
		} `json:"issue"`
	}
	if err := p.doGraphQL(ctx, query, map[string]any{"id": id}, &resp); err != nil {
		return nil, err
	}
	if resp.Issue == nil {
		return nil, fmt.Errorf("linear story %q not found", id)
	}
	comments := make([]plugins.StoryComment, 0, len(resp.Issue.Comments.Nodes))
	for _, c := range resp.Issue.Comments.Nodes {
		author := "Linear User"
		if c.User != nil {
			if strings.TrimSpace(c.User.Name) != "" {
				author = c.User.Name
			} else if strings.TrimSpace(c.User.Email) != "" {
				author = c.User.Email
			}
		}
		comments = append(comments, plugins.StoryComment{
			ID:        c.ID,
			StoryID:   resp.Issue.ID,
			Author:    author,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			URL:       c.URL,
		})
	}
	return comments, nil
}

func (p *LinearProvider) AddComment(ctx context.Context, storyID string, body string) (plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	text := strings.TrimSpace(body)
	if id == "" || text == "" {
		return plugins.StoryComment{}, errors.New("linear story_id and comment body are required")
	}

	// Resolve identifier (e.g. CON-18) to UUID when needed because commentCreate expects issueId UUID.
	issueUUID := id
	if !looksLikeUUID(id) {
		st, err := p.GetStory(ctx, id)
		if err != nil {
			return plugins.StoryComment{}, err
		}
		if st.ID != "" {
			issueUUID = st.ID
		}
	}

	const mutation = `
mutation ConduitAddComment($issueId: String!, $body: String!) {
  commentCreate(input: { issueId: $issueId, body: $body }) {
    success
    comment {
      id
      body
      createdAt
      url
      user { name email }
    }
  }
}`
	var resp struct {
		CommentCreate struct {
			Success bool `json:"success"`
			Comment *struct {
				ID        string    `json:"id"`
				Body      string    `json:"body"`
				CreatedAt time.Time `json:"createdAt"`
				URL       string    `json:"url"`
				User      *struct {
					Name  string `json:"name"`
					Email string `json:"email"`
				} `json:"user"`
			} `json:"comment"`
		} `json:"commentCreate"`
	}
	if err := p.doGraphQL(ctx, mutation, map[string]any{
		"issueId": issueUUID,
		"body":    text,
	}, &resp); err != nil {
		return plugins.StoryComment{}, err
	}
	if !resp.CommentCreate.Success || resp.CommentCreate.Comment == nil {
		return plugins.StoryComment{}, errors.New("linear commentCreate did not succeed")
	}
	p.listCache.InvalidateAll()
	c := resp.CommentCreate.Comment
	author := "Linear User"
	if c.User != nil && strings.TrimSpace(c.User.Name) != "" {
		author = c.User.Name
	}
	return plugins.StoryComment{
		ID:        c.ID,
		StoryID:   issueUUID,
		Author:    author,
		Body:      c.Body,
		CreatedAt: c.CreatedAt,
		URL:       c.URL,
	}, nil
}

func (p *LinearProvider) TransitionStory(ctx context.Context, storyID string, status string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	target := strings.TrimSpace(status)
	if id == "" || target == "" {
		return plugins.Story{}, errors.New("linear story_id and target status are required")
	}

	const stateLookup = `
query ConduitIssueStates($id: String!) {
  issue(id: $id) {
    id
    team {
      states(first: 50) {
        nodes { id name type }
      }
    }
  }
}`
	var lookupResp struct {
		Issue *struct {
			ID   string `json:"id"`
			Team *struct {
				States struct {
					Nodes []linearWorkflowState `json:"nodes"`
				} `json:"states"`
			} `json:"team"`
		} `json:"issue"`
	}
	if err := p.doGraphQL(ctx, stateLookup, map[string]any{"id": id}, &lookupResp); err != nil {
		return plugins.Story{}, err
	}
	if lookupResp.Issue == nil || lookupResp.Issue.Team == nil {
		return plugins.Story{}, fmt.Errorf("linear story %q or team states not found", id)
	}
	matchedStateID := matchLinearState(lookupResp.Issue.Team.States.Nodes, target)
	if matchedStateID == "" {
		return plugins.Story{}, fmt.Errorf("no Linear workflow state matches %q", target)
	}

	const mutation = `
mutation ConduitTransitionIssue($id: String!, $stateId: String!) {
  issueUpdate(id: $id, input: { stateId: $stateId }) {
    success
    issue {
      id
      identifier
      title
      description
      priority
      url
      updatedAt
      state { id name type }
      team { id key name }
      assignee { name email }
      labels { nodes { name } }
    }
  }
}`
	var mutResp struct {
		IssueUpdate struct {
			Success bool             `json:"success"`
			Issue   *linearIssueNode `json:"issue"`
		} `json:"issueUpdate"`
	}
	if err := p.doGraphQL(ctx, mutation, map[string]any{
		"id":      lookupResp.Issue.ID,
		"stateId": matchedStateID,
	}, &mutResp); err != nil {
		return plugins.Story{}, err
	}
	if !mutResp.IssueUpdate.Success || mutResp.IssueUpdate.Issue == nil {
		return plugins.Story{}, errors.New("linear issueUpdate did not succeed")
	}
	p.listCache.InvalidateAll()
	return mutResp.IssueUpdate.Issue.toStory(), nil
}

func (p *LinearProvider) doGraphQL(ctx context.Context, query string, variables map[string]any, out any) error {
	if p.resolveToken == nil {
		return errors.New("linear credential resolver is not configured")
	}
	token, err := p.resolveToken(ctx)
	if err != nil {
		return fmt.Errorf("resolve linear token: %w", err)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("linear API key is empty; configure Linear in Settings -> Plugins & Credentials")
	}
	if err := p.limiter.Acquire(); err != nil {
		return err
	}
	endpoint, err := validateHTTPSOrLoopback(p.endpoint)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	trimmedToken := strings.TrimSpace(token)
	if strings.HasPrefix(strings.ToLower(trimmedToken), "bearer ") {
		req.Header.Set("Authorization", trimmedToken)
	} else if strings.HasPrefix(trimmedToken, "lin_api_") {
		// Linear personal API keys are sent directly in the Authorization header.
		req.Header.Set("Authorization", trimmedToken)
	} else {
		// OAuth 2.1 access tokens (lin_oauth_... or JWT/opaque tokens) use Bearer auth.
		req.Header.Set("Authorization", "Bearer "+trimmedToken)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("linear request failed: %s", redactShortMessage(err.Error(), token))
	}
	defer resp.Body.Close()

	p.limiter.ObserveResponse(resp.StatusCode, resp.Header)

	body, _, rerr := readBoundedBody(resp.Body)
	if rerr != nil {
		return fmt.Errorf("read linear response: %w", rerr)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return &RateLimitError{
			Provider:   "linear",
			RetryAfter: 30 * time.Second,
			Message:    redactShortMessage(string(body), token),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("linear API status %d: %s", resp.StatusCode, redactShortMessage(string(body), token))
	}

	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return fmt.Errorf("decode linear response: %w", err)
	}
	if len(envelope.Errors) > 0 {
		return fmt.Errorf("linear GraphQL error: %s", redactShortMessage(envelope.Errors[0].Message, token))
	}
	if out != nil && len(envelope.Data) > 0 {
		if err := json.Unmarshal(envelope.Data, out); err != nil {
			return fmt.Errorf("decode linear data: %w", err)
		}
	}
	return nil
}

type linearWorkflowState struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type linearIssueNode struct {
	ID          string               `json:"id"`
	Identifier  string               `json:"identifier"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Priority    int                  `json:"priority"`
	URL         string               `json:"url"`
	UpdatedAt   *time.Time           `json:"updatedAt"`
	State       *linearWorkflowState `json:"state"`
	Team        *struct {
		ID   string `json:"id"`
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"team"`
	Assignee *struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"assignee"`
	Labels struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
}

func (n linearIssueNode) toStory() plugins.Story {
	statusName := "Backlog"
	statusKind := "backlog"
	if n.State != nil {
		if strings.TrimSpace(n.State.Name) != "" {
			statusName = n.State.Name
		}
		statusKind = normalizeLinearStateKind(n.State.Name, n.State.Type)
	}
	assignee := ""
	if n.Assignee != nil {
		if strings.TrimSpace(n.Assignee.Name) != "" {
			assignee = n.Assignee.Name
		} else {
			assignee = n.Assignee.Email
		}
	}
	team := ""
	if n.Team != nil {
		if strings.TrimSpace(n.Team.Key) != "" {
			team = n.Team.Key
		} else {
			team = n.Team.Name
		}
	}
	labels := make([]string, 0, len(n.Labels.Nodes))
	for _, l := range n.Labels.Nodes {
		if name := strings.TrimSpace(l.Name); name != "" {
			labels = append(labels, name)
		}
	}
	priority := n.Priority
	if priority <= 0 || priority > 4 {
		priority = 3
	}
	key := n.Identifier
	if key == "" {
		key = n.ID
	}
	return plugins.Story{
		ID:          n.ID,
		Key:         key,
		Title:       n.Title,
		Description: n.Description,
		Status:      statusName,
		StatusKind:  statusKind,
		Priority:    priority,
		Assignee:    assignee,
		Team:        team,
		URL:         n.URL,
		Labels:      labels,
		Metadata: map[string]string{
			"provider": "linear",
		},
		UpdatedAt: n.UpdatedAt,
	}
}

func normalizeLinearStateKind(name, stateType string) string {
	lowerName := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(lowerName, "review") || strings.Contains(lowerName, "qa") {
		return "in_review"
	}
	switch strings.ToLower(strings.TrimSpace(stateType)) {
	case "completed", "canceled", "cancelled":
		return "done"
	case "started":
		return "in_progress"
	default:
		return "backlog"
	}
}

func matchLinearState(states []linearWorkflowState, target string) string {
	want := strings.ToLower(strings.TrimSpace(target))
	// 1. Exact state name match.
	for _, st := range states {
		if strings.ToLower(strings.TrimSpace(st.Name)) == want {
			return st.ID
		}
	}
	// 2. Canonical Conduit Kanban status match ("backlog", "in_progress", "in_review", "done").
	wantKind := canonicalTargetKind(want)
	for _, st := range states {
		if normalizeLinearStateKind(st.Name, st.Type) == wantKind {
			return st.ID
		}
	}
	// 3. Fallback: substring match on state name.
	for _, st := range states {
		if strings.Contains(strings.ToLower(st.Name), want) {
			return st.ID
		}
	}
	return ""
}

func canonicalTargetKind(want string) string {
	switch strings.ToLower(strings.TrimSpace(want)) {
	case "done", "completed", "closed":
		return "done"
	case "in_review", "in review", "review":
		return "in_review"
	case "in_progress", "in progress", "started", "active":
		return "in_progress"
	default:
		return "backlog"
	}
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	return s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

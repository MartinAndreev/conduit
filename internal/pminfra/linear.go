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

// LinearAuth carries the resolved Linear token and an optional Streamable HTTP
// MCP endpoint when using MCP-scoped OAuth tokens (e.g. https://mcp.linear.app/mcp).
type LinearAuth struct {
	Token       string
	MCPEndpoint string
}

// LinearOptions configures the official Linear GraphQL / Remote MCP PMProvider adapter.
type LinearOptions struct {
	Endpoint     string
	HTTPClient   *http.Client
	ResolveToken func(ctx context.Context) (string, error)
	ResolveAuth  func(ctx context.Context) (LinearAuth, error)
	RateLimiter  *RateLimiter
	CacheTTL     time.Duration
	Now          func() time.Time
}

// LinearProvider implements plugins.PMProvider against the official Linear
// GraphQL API (for API keys / standard OAuth) and Linear Remote MCP (for
// MCP-scoped OAuth tokens) using credentials resolved exclusively from OS Keychain.
type LinearProvider struct {
	endpoint     string
	client       *http.Client
	mcp          *StreamableMCPClient
	resolveToken func(ctx context.Context) (string, error)
	resolveAuth  func(ctx context.Context) (LinearAuth, error)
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
		mcp:          NewStreamableMCPClient(client),
		resolveToken: opts.ResolveToken,
		resolveAuth:  opts.ResolveAuth,
		limiter:      limiter,
		listCache:    newTTLCache[[]plugins.Story](opts.CacheTTL, opts.Now),
	}
}

func (p *LinearProvider) loadAuth(ctx context.Context) (LinearAuth, error) {
	if p.resolveAuth != nil {
		auth, err := p.resolveAuth(ctx)
		if err != nil {
			return LinearAuth{}, fmt.Errorf("resolve linear credential: %w", err)
		}
		auth.Token = strings.TrimSpace(auth.Token)
		auth.MCPEndpoint = strings.TrimSpace(auth.MCPEndpoint)
		if auth.Token == "" {
			return LinearAuth{}, errors.New("linear API key is empty; configure Linear in Settings -> Plugins & Credentials")
		}
		return auth, nil
	}
	if p.resolveToken == nil {
		return LinearAuth{}, errors.New("linear credential resolver is not configured")
	}
	tok, err := p.resolveToken(ctx)
	if err != nil {
		return LinearAuth{}, fmt.Errorf("resolve linear token: %w", err)
	}
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return LinearAuth{}, errors.New("linear API key is empty; configure Linear in Settings -> Plugins & Credentials")
	}
	return LinearAuth{Token: tok}, nil
}

// RateLimitStatus reports current Linear quota and cooldown state.
func (p *LinearProvider) RateLimitStatus() RateLimitSnapshot {
	return p.limiter.Snapshot()
}

func (p *LinearProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	healthy := false
	if auth, err := p.loadAuth(ctx); err == nil && auth.Token != "" {
		healthy = true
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

	if auth, err := p.loadAuth(ctx); err == nil && auth.MCPEndpoint != "" {
		return p.listStoriesMCP(ctx, auth, filter, limit, cacheKey)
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
	if auth, err := p.loadAuth(ctx); err == nil && auth.MCPEndpoint != "" {
		return p.getStoryMCP(ctx, auth, id)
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
	if auth, err := p.loadAuth(ctx); err == nil && auth.MCPEndpoint != "" {
		return p.listCommentsMCP(ctx, auth, id)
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
	if auth, err := p.loadAuth(ctx); err == nil && auth.MCPEndpoint != "" {
		return p.addCommentMCP(ctx, auth, id, text)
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
	if auth, err := p.loadAuth(ctx); err == nil && auth.MCPEndpoint != "" {
		return p.transitionStoryMCP(ctx, auth, id, target)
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
	auth, err := p.loadAuth(ctx)
	if err != nil {
		return err
	}
	token := auth.Token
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
		if strings.Contains(lowerName, "done") || strings.Contains(lowerName, "completed") || strings.Contains(lowerName, "cancel") || strings.Contains(lowerName, "closed") || strings.Contains(lowerName, "duplicate") {
			return "done"
		}
		if strings.Contains(lowerName, "progress") || strings.Contains(lowerName, "started") || strings.Contains(lowerName, "active") || strings.Contains(lowerName, "doing") {
			return "in_progress"
		}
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

type mcpLinearIssue struct {
	ID          string          `json:"id"`
	Identifier  string          `json:"identifier"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      json.RawMessage `json:"status"`
	Priority    json.RawMessage `json:"priority"`
	URL         string          `json:"url"`
	UpdatedAt   *time.Time      `json:"updatedAt"`
	Trashed     bool            `json:"trashed"`
	Team        *struct {
		ID   string `json:"id"`
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"team"`
	Project *struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Identifier string `json:"identifier"`
	} `json:"project"`
	Assignee *struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"assignee"`
	Labels []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"labels"`
}

func (n mcpLinearIssue) toStory() plugins.Story {
	statusName, statusType := parseMCPLinearStatus(n.Status)
	if statusName == "" {
		statusName = "Backlog"
	}
	statusKind := normalizeLinearStateKind(statusName, statusType)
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
	labels := make([]string, 0, len(n.Labels))
	for _, l := range n.Labels {
		if name := strings.TrimSpace(l.Name); name != "" {
			labels = append(labels, name)
		}
	}
	key := strings.TrimSpace(n.Identifier)
	if key == "" {
		key = n.ID
	}
	issueURL := strings.TrimSpace(n.URL)
	if issueURL == "" && key != "" {
		issueURL = "https://linear.app/issue/" + key
	}
	meta := map[string]string{
		"provider":  "linear",
		"transport": "mcp",
	}
	if n.Project != nil && strings.TrimSpace(n.Project.Name) != "" {
		meta["project"] = strings.TrimSpace(n.Project.Name)
	}
	return plugins.Story{
		ID:          n.ID,
		Key:         key,
		Title:       n.Title,
		Description: n.Description,
		Status:      statusName,
		StatusKind:  statusKind,
		Priority:    parseMCPLinearPriority(n.Priority),
		Assignee:    assignee,
		Team:        team,
		URL:         issueURL,
		Labels:      labels,
		Metadata:    meta,
		UpdatedAt:   n.UpdatedAt,
	}
}

func parseMCPLinearStatus(raw json.RawMessage) (name, stateType string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s), ""
	}
	var obj struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if json.Unmarshal(trimmed, &obj) == nil {
		return strings.TrimSpace(obj.Name), strings.TrimSpace(obj.Type)
	}
	return "", ""
}

func parseMCPLinearPriority(raw json.RawMessage) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 3
	}
	var num int
	if json.Unmarshal(trimmed, &num) == nil {
		if num >= 1 && num <= 4 {
			return num
		}
		return 3
	}
	var label string
	if json.Unmarshal(trimmed, &label) == nil {
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "urgent":
			return 1
		case "high":
			return 2
		case "medium":
			return 3
		case "low":
			return 4
		}
	}
	return 3
}

func (p *LinearProvider) listStoriesMCP(
	ctx context.Context,
	auth LinearAuth,
	filter plugins.StoryFilter,
	limit int,
	cacheKey string,
) ([]plugins.Story, error) {
	if err := p.limiter.Acquire(); err != nil {
		return nil, err
	}
	endpoint, err := validateHTTPSOrLoopback(auth.MCPEndpoint)
	if err != nil {
		return nil, err
	}
	mcpLimit := limit
	if mcpLimit <= 0 || mcpLimit > 50 {
		mcpLimit = 50
	}
	args := map[string]any{
		"view":  map[string]any{"type": "All"},
		"limit": mcpLimit,
	}
	res, err := p.mcp.CallTool(ctx, endpoint, auth.Token, "ListIssues", args)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Issues []mcpLinearIssue `json:"issues"`
	}
	raw := res.StructuredContent
	if len(raw) == 0 {
		raw = []byte(res.Text)
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode linear MCP ListIssues response: %w", err)
	}

	wantTeam := strings.ToLower(strings.TrimSpace(filter.Team))
	wantProj := strings.ToLower(strings.TrimSpace(filter.ProjectKey))
	wantStatus := strings.ToLower(strings.TrimSpace(filter.Status))
	wantQuery := strings.ToLower(strings.TrimSpace(filter.Query))

	stories := make([]plugins.Story, 0, len(payload.Issues))
	for _, iss := range payload.Issues {
		if iss.Trashed {
			continue
		}
		st := iss.toStory()
		if wantTeam != "" && !strings.EqualFold(st.Team, wantTeam) {
			continue
		}
		if wantProj != "" && !strings.Contains(strings.ToLower(st.Metadata["project"]), wantProj) && !strings.EqualFold(st.Team, wantProj) {
			continue
		}
		if wantStatus != "" && !strings.Contains(strings.ToLower(st.Status), wantStatus) && !strings.EqualFold(st.StatusKind, wantStatus) {
			continue
		}
		if wantQuery != "" && !strings.Contains(strings.ToLower(st.Title), wantQuery) && !strings.Contains(strings.ToLower(st.Key), wantQuery) {
			continue
		}
		stories = append(stories, st)
	}
	p.listCache.Set(cacheKey, stories)
	return stories, nil
}

func (p *LinearProvider) getStoryMCP(ctx context.Context, auth LinearAuth, id string) (plugins.Story, error) {
	stories, err := p.listStoriesMCP(ctx, auth, plugins.StoryFilter{Limit: 50}, 50, "list|||||50")
	if err != nil {
		return plugins.Story{}, err
	}
	for _, st := range stories {
		if strings.EqualFold(st.ID, id) || strings.EqualFold(st.Key, id) {
			return st, nil
		}
	}
	return plugins.Story{}, fmt.Errorf("linear story %q not found", id)
}

func (p *LinearProvider) listCommentsMCP(ctx context.Context, auth LinearAuth, id string) ([]plugins.StoryComment, error) {
	if err := p.limiter.Acquire(); err != nil {
		return nil, err
	}
	endpoint, err := validateHTTPSOrLoopback(auth.MCPEndpoint)
	if err != nil {
		return nil, err
	}
	res, err := p.mcp.CallTool(ctx, endpoint, auth.Token, "QueryIssueActivity", map[string]any{
		"issues":  []map[string]any{{"id": id}},
		"include": []string{"comments"},
	})
	if err != nil {
		return nil, err
	}
	raw := res.StructuredContent
	if len(raw) == 0 {
		raw = []byte(res.Text)
	}
	type mcpComment struct {
		ID        string    `json:"id"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"createdAt"`
		URL       string    `json:"url"`
		User      *struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"user"`
		Author *struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"author"`
	}
	var payload struct {
		Issues []struct {
			ID       string       `json:"id"`
			Comments []mcpComment `json:"comments"`
		} `json:"issues"`
		Comments []mcpComment `json:"comments"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode linear MCP comments: %w", err)
	}
	var items []mcpComment
	storyID := id
	if len(payload.Issues) > 0 {
		if payload.Issues[0].ID != "" {
			storyID = payload.Issues[0].ID
		}
		items = payload.Issues[0].Comments
	} else {
		items = payload.Comments
	}
	out := make([]plugins.StoryComment, 0, len(items))
	for _, c := range items {
		author := "Linear User"
		if c.User != nil && strings.TrimSpace(c.User.Name) != "" {
			author = c.User.Name
		} else if c.Author != nil && strings.TrimSpace(c.Author.Name) != "" {
			author = c.Author.Name
		}
		out = append(out, plugins.StoryComment{
			ID:        c.ID,
			StoryID:   storyID,
			Author:    author,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			URL:       c.URL,
		})
	}
	return out, nil
}

func (p *LinearProvider) addCommentMCP(ctx context.Context, auth LinearAuth, id, text string) (plugins.StoryComment, error) {
	if err := p.limiter.Acquire(); err != nil {
		return plugins.StoryComment{}, err
	}
	endpoint, err := validateHTTPSOrLoopback(auth.MCPEndpoint)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	res, err := p.mcp.CallTool(ctx, endpoint, auth.Token, "PostComment", map[string]any{
		"target": map[string]any{
			"type": "issue",
			"id":   id,
		},
		"body": text,
	})
	if err != nil {
		return plugins.StoryComment{}, err
	}
	p.listCache.InvalidateAll()
	var payload struct {
		Comment *struct {
			ID        string    `json:"id"`
			Body      string    `json:"body"`
			CreatedAt time.Time `json:"createdAt"`
			URL       string    `json:"url"`
		} `json:"comment"`
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	raw := res.StructuredContent
	if len(raw) == 0 {
		raw = []byte(res.Text)
	}
	_ = json.Unmarshal(raw, &payload)
	cmt := plugins.StoryComment{
		ID:        payload.ID,
		StoryID:   id,
		Author:    "Linear User",
		Body:      text,
		CreatedAt: time.Now().UTC(),
		URL:       payload.URL,
	}
	if payload.Comment != nil {
		if payload.Comment.ID != "" {
			cmt.ID = payload.Comment.ID
		}
		if payload.Comment.Body != "" {
			cmt.Body = payload.Comment.Body
		}
		if !payload.Comment.CreatedAt.IsZero() {
			cmt.CreatedAt = payload.Comment.CreatedAt
		}
		if payload.Comment.URL != "" {
			cmt.URL = payload.Comment.URL
		}
	}
	return cmt, nil
}

func (p *LinearProvider) transitionStoryMCP(ctx context.Context, auth LinearAuth, id, target string) (plugins.Story, error) {
	if err := p.limiter.Acquire(); err != nil {
		return plugins.Story{}, err
	}
	endpoint, err := validateHTTPSOrLoopback(auth.MCPEndpoint)
	if err != nil {
		return plugins.Story{}, err
	}
	stateName := target
	switch canonicalTargetKind(target) {
	case "backlog":
		if strings.EqualFold(target, "backlog") {
			stateName = "Backlog"
		}
	case "in_progress":
		if strings.EqualFold(target, "in_progress") {
			stateName = "In Progress"
		}
	case "in_review":
		if strings.EqualFold(target, "in_review") {
			stateName = "In Review"
		}
	case "done":
		if strings.EqualFold(target, "done") {
			stateName = "Done"
		}
	}
	_, err = p.mcp.CallTool(ctx, endpoint, auth.Token, "UpdateIssue", map[string]any{
		"id":    id,
		"state": stateName,
	})
	if err != nil {
		return plugins.Story{}, err
	}
	p.listCache.InvalidateAll()
	return p.getStoryMCP(ctx, auth, id)
}

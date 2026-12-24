package pminfra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	defaultClickUpBaseURL     = "https://api.clickup.com/api/v2"
	defaultClickUpDailyBudget = 100 // Spec 020 conservative free-tier guard
)

// ClickUpOptions configures the official ClickUp REST v2 PMProvider adapter.
type ClickUpOptions struct {
	BaseURL      string
	HTTPClient   *http.Client
	ResolveToken func(ctx context.Context) (string, error)
	RateLimiter  *RateLimiter
	CacheTTL     time.Duration
	Now          func() time.Time
}

// ClickUpProvider implements plugins.PMProvider over ClickUp REST API v2 with
// strict daily + per-minute rate-limit protection and read caching.
type ClickUpProvider struct {
	baseURL      string
	client       *http.Client
	resolveToken func(ctx context.Context) (string, error)
	limiter      *RateLimiter
	listCache    *ttlCache[[]plugins.Story]
}

var (
	_ plugins.PMProvider = (*ClickUpProvider)(nil)
	_ RateLimitInspector = (*ClickUpProvider)(nil)
)

// NewClickUpProvider creates a ClickUp PMProvider guarded against free-tier quota burn.
func NewClickUpProvider(opts ClickUpOptions) *ClickUpProvider {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultClickUpBaseURL
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	limiter := opts.RateLimiter
	if limiter == nil {
		limiter = NewRateLimiter(RateLimiterConfig{
			Provider:    "clickup",
			WindowLimit: 30,
			Window:      time.Minute,
			DailyLimit:  defaultClickUpDailyBudget,
			Now:         opts.Now,
		})
	}
	cacheTTL := opts.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = 30 * time.Second
	}
	return &ClickUpProvider{
		baseURL:      baseURL,
		client:       client,
		resolveToken: opts.ResolveToken,
		limiter:      limiter,
		listCache:    newTTLCache[[]plugins.Story](cacheTTL, opts.Now),
	}
}

func (p *ClickUpProvider) RateLimitStatus() RateLimitSnapshot {
	return p.limiter.Snapshot()
}

func (p *ClickUpProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	healthy := false
	if p.resolveToken != nil {
		if tok, err := p.resolveToken(ctx); err == nil && strings.TrimSpace(tok) != "" {
			healthy = true
		}
	}
	return plugins.ProviderInfo{
		PluginID:     "conduit.clickup",
		ProviderName: "clickup",
		Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
		Version:      "1.0.0",
		Healthy:      healthy,
	}, nil
}

func (p *ClickUpProvider) ListStories(ctx context.Context, filter plugins.StoryFilter) ([]plugins.Story, error) {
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

	var path string
	if listID := strings.TrimSpace(filter.ProjectKey); listID != "" && isAllDigits(listID) {
		path = fmt.Sprintf("/list/%s/task?include_closed=true", url.PathEscape(listID))
	} else {
		teamID := strings.TrimSpace(filter.Team)
		if teamID == "" {
			var teamsResp struct {
				Teams []struct {
					ID string `json:"id"`
				} `json:"teams"`
			}
			if err := p.doJSON(ctx, http.MethodGet, "/team", nil, &teamsResp); err != nil {
				return nil, err
			}
			if len(teamsResp.Teams) == 0 {
				return []plugins.Story{}, nil
			}
			teamID = teamsResp.Teams[0].ID
		}
		path = fmt.Sprintf("/team/%s/task?include_closed=true", url.PathEscape(teamID))
	}

	var resp struct {
		Tasks []clickUpTask `json:"tasks"`
	}
	if err := p.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}

	q := strings.ToLower(strings.TrimSpace(filter.Query))
	statusFilter := strings.ToLower(strings.TrimSpace(filter.Status))
	stories := make([]plugins.Story, 0, len(resp.Tasks))
	for _, task := range resp.Tasks {
		st := task.toStory()
		if statusFilter != "" && !strings.EqualFold(st.StatusKind, statusFilter) && !strings.EqualFold(st.Status, statusFilter) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(st.Key+" "+st.Title+" "+st.Description), q) {
			continue
		}
		stories = append(stories, st)
		if len(stories) >= limit {
			break
		}
	}
	p.listCache.Set(cacheKey, stories)
	return stories, nil
}

func (p *ClickUpProvider) GetStory(ctx context.Context, storyID string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return plugins.Story{}, errors.New("clickup story_id is required")
	}
	var task clickUpTask
	if err := p.doJSON(ctx, http.MethodGet, "/task/"+url.PathEscape(id), nil, &task); err != nil {
		return plugins.Story{}, err
	}
	return task.toStory(), nil
}

func (p *ClickUpProvider) ListComments(ctx context.Context, storyID string) ([]plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return nil, errors.New("clickup story_id is required")
	}
	var resp struct {
		Comments []clickUpComment `json:"comments"`
	}
	if err := p.doJSON(ctx, http.MethodGet, fmt.Sprintf("/task/%s/comment", url.PathEscape(id)), nil, &resp); err != nil {
		return nil, err
	}
	out := make([]plugins.StoryComment, 0, len(resp.Comments))
	for _, c := range resp.Comments {
		out = append(out, c.toStoryComment(id))
	}
	return out, nil
}

func (p *ClickUpProvider) AddComment(ctx context.Context, storyID string, body string) (plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	text := strings.TrimSpace(body)
	if id == "" || text == "" {
		return plugins.StoryComment{}, errors.New("clickup story_id and comment body are required")
	}
	var created struct {
		ID   any    `json:"id"`
		Date string `json:"date"`
	}
	if err := p.doJSON(ctx, http.MethodPost, fmt.Sprintf("/task/%s/comment", url.PathEscape(id)), map[string]any{
		"comment_text": text,
	}, &created); err != nil {
		return plugins.StoryComment{}, err
	}
	p.listCache.InvalidateAll()
	ts := parseClickUpEpochMillis(created.Date)
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	return plugins.StoryComment{
		ID:        fmt.Sprint(created.ID),
		StoryID:   id,
		Author:    "ClickUp User",
		Body:      text,
		CreatedAt: ts,
	}, nil
}

func (p *ClickUpProvider) TransitionStory(ctx context.Context, storyID string, status string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	target := strings.TrimSpace(status)
	if id == "" || target == "" {
		return plugins.Story{}, errors.New("clickup story_id and target status are required")
	}
	var updated clickUpTask
	if err := p.doJSON(ctx, http.MethodPut, "/task/"+url.PathEscape(id), map[string]any{
		"status": clickUpStatusPayload(target),
	}, &updated); err != nil {
		return plugins.Story{}, err
	}
	p.listCache.InvalidateAll()
	return updated.toStory(), nil
}

func (p *ClickUpProvider) doJSON(ctx context.Context, method, path string, bodyPayload any, out any) error {
	if p.resolveToken == nil {
		return errors.New("clickup credential resolver is not configured")
	}
	token, err := p.resolveToken(ctx)
	if err != nil {
		return fmt.Errorf("resolve clickup token: %w", err)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("clickup API token is empty; configure ClickUp in Settings -> Plugins & Credentials")
	}
	if err := p.limiter.Acquire(); err != nil {
		return err
	}
	baseURL, err := validateHTTPSOrLoopback(p.baseURL)
	if err != nil {
		return err
	}
	var bodyReader *bytes.Reader
	if bodyPayload != nil {
		encoded, err := json.Marshal(bodyPayload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if bodyPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// ClickUp personal tokens (pk_...) are sent directly in Authorization header.
	req.Header.Set("Authorization", token)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("clickup request failed: %s", redactShortMessage(err.Error(), token))
	}
	defer resp.Body.Close()

	p.limiter.ObserveResponse(resp.StatusCode, resp.Header)

	raw, _, rerr := readBoundedBody(resp.Body)
	if rerr != nil {
		return fmt.Errorf("read clickup response: %w", rerr)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return &RateLimitError{
			Provider:   "clickup",
			RetryAfter: 30 * time.Second,
			Message:    redactShortMessage(string(raw), token),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("clickup API status %d: %s", resp.StatusCode, redactShortMessage(string(raw), token))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode clickup response: %w", err)
		}
	}
	return nil
}

type clickUpTask struct {
	ID          string `json:"id"`
	CustomID    string `json:"custom_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TextContent string `json:"text_content"`
	URL         string `json:"url"`
	DateUpdated string `json:"date_updated"`
	Status      *struct {
		Status string `json:"status"`
		Type   string `json:"type"`
	} `json:"status"`
	Priority *struct {
		ID       string `json:"id"`
		Priority string `json:"priority"`
	} `json:"priority"`
	Assignees []struct {
		Username string `json:"username"`
		Email    string `json:"email"`
	} `json:"assignees"`
	Tags []struct {
		Name string `json:"name"`
	} `json:"tags"`
	List *struct {
		Name string `json:"name"`
	} `json:"list"`
}

func (t clickUpTask) toStory() plugins.Story {
	statusName := "Backlog"
	statusType := ""
	if t.Status != nil {
		if t.Status.Status != "" {
			statusName = t.Status.Status
		}
		statusType = t.Status.Type
	}
	statusKind := normalizeClickUpStatusKind(statusName, statusType)
	desc := t.Description
	if strings.TrimSpace(desc) == "" {
		desc = t.TextContent
	}
	assignee := ""
	if len(t.Assignees) > 0 {
		if t.Assignees[0].Username != "" {
			assignee = t.Assignees[0].Username
		} else {
			assignee = t.Assignees[0].Email
		}
	}
	labels := make([]string, 0, len(t.Tags))
	for _, tag := range t.Tags {
		if name := strings.TrimSpace(tag.Name); name != "" {
			labels = append(labels, name)
		}
	}
	team := ""
	if t.List != nil {
		team = t.List.Name
	}
	key := t.CustomID
	if key == "" {
		key = "CU-" + t.ID
	}
	priority := 3
	if t.Priority != nil {
		if n, err := strconv.Atoi(t.Priority.ID); err == nil && n >= 1 && n <= 4 {
			priority = n
		}
	}
	var updatedAt *time.Time
	if ts := parseClickUpEpochMillis(t.DateUpdated); !ts.IsZero() {
		updatedAt = &ts
	}
	return plugins.Story{
		ID:          t.ID,
		Key:         key,
		Title:       t.Name,
		Description: desc,
		Status:      statusName,
		StatusKind:  statusKind,
		Priority:    priority,
		Assignee:    assignee,
		Team:        team,
		URL:         t.URL,
		Labels:      labels,
		Metadata: map[string]string{
			"provider": "clickup",
		},
		UpdatedAt: updatedAt,
	}
}

type clickUpComment struct {
	ID          string `json:"id"`
	CommentText string `json:"comment_text"`
	Date        string `json:"date"`
	User        *struct {
		Username string `json:"username"`
		Email    string `json:"email"`
	} `json:"user"`
}

func (c clickUpComment) toStoryComment(storyID string) plugins.StoryComment {
	author := "ClickUp User"
	if c.User != nil {
		if c.User.Username != "" {
			author = c.User.Username
		} else if c.User.Email != "" {
			author = c.User.Email
		}
	}
	return plugins.StoryComment{
		ID:        c.ID,
		StoryID:   storyID,
		Author:    author,
		Body:      c.CommentText,
		CreatedAt: parseClickUpEpochMillis(c.Date),
	}
}

func normalizeClickUpStatusKind(name, statusType string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(lower, "review") || strings.Contains(lower, "qa") {
		return "in_review"
	}
	switch strings.ToLower(strings.TrimSpace(statusType)) {
	case "closed", "done":
		return "done"
	}
	switch {
	case strings.Contains(lower, "done") || strings.Contains(lower, "complete") || strings.Contains(lower, "closed"):
		return "done"
	case strings.Contains(lower, "progress") || strings.Contains(lower, "active") || strings.Contains(lower, "doing"):
		return "in_progress"
	default:
		return "backlog"
	}
}

func clickUpStatusPayload(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "in_progress":
		return "in progress"
	case "in_review":
		return "in review"
	case "done":
		return "complete"
	case "backlog":
		return "to do"
	default:
		return strings.TrimSpace(status)
	}
}

func parseClickUpEpochMillis(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	ms, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

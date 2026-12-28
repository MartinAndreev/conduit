package pminfra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// JiraCredential holds the resolved Jira site URL, optional account email,
// optional Atlassian Remote MCP endpoint, and token.
type JiraCredential struct {
	BaseURL     string
	Email       string
	Token       string
	MCPEndpoint string
}

type jiraMCPSite struct {
	CloudID string
	SiteURL string
}

// JiraOptions configures the official Atlassian Jira REST v3 / Remote MCP PMProvider adapter.
type JiraOptions struct {
	BaseURL           string
	HTTPClient        *http.Client
	ResolveCredential func(ctx context.Context) (JiraCredential, error)
	RateLimiter       *RateLimiter
	CacheTTL          time.Duration
	Now               func() time.Time
}

// JiraProvider implements plugins.PMProvider over Atlassian Jira REST API v3
// and Atlassian Remote MCP (for MCP-scoped OAuth tokens).
type JiraProvider struct {
	defaultBaseURL string
	client         *http.Client
	mcp            *StreamableMCPClient
	resolveCred    func(ctx context.Context) (JiraCredential, error)
	limiter        *RateLimiter
	listCache      *ttlCache[[]plugins.Story]

	siteMu   sync.Mutex
	mcpSites map[string]jiraMCPSite
}

var (
	_ plugins.PMProvider = (*JiraProvider)(nil)
	_ RateLimitInspector = (*JiraProvider)(nil)
)

// ParseJiraAccount parses the non-secret Account string stored in OS Keychain
// for Jira. Supported formats:
//   - "https://company.atlassian.net|dev@company.com"
//   - "https://company.atlassian.net"
//   - "dev@company.com" (falls back to defaultBaseURL or JIRA_BASE_URL)
func ParseJiraAccount(account, defaultBaseURL string) (baseURL, email string) {
	trimmed := strings.TrimSpace(account)
	if idx := strings.Index(trimmed, "|"); idx >= 0 {
		baseURL = strings.TrimSpace(trimmed[:idx])
		email = strings.TrimSpace(trimmed[idx+1:])
	} else if strings.HasPrefix(strings.ToLower(trimmed), "https://") || strings.HasPrefix(strings.ToLower(trimmed), "http://") {
		baseURL = trimmed
	} else {
		email = trimmed
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(defaultBaseURL)
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("JIRA_BASE_URL"))
	}
	return baseURL, email
}

// NewJiraProvider creates an Atlassian Jira PMProvider with rate-limit and SSRF guards.
func NewJiraProvider(opts JiraOptions) *JiraProvider {
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	limiter := opts.RateLimiter
	if limiter == nil {
		limiter = NewRateLimiter(RateLimiterConfig{
			Provider:    "jira",
			WindowLimit: 60,
			Window:      time.Minute,
			Now:         opts.Now,
		})
	}
	return &JiraProvider{
		defaultBaseURL: strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/"),
		client:         client,
		mcp:            NewStreamableMCPClient(client),
		resolveCred:    opts.ResolveCredential,
		limiter:        limiter,
		listCache:      newTTLCache[[]plugins.Story](opts.CacheTTL, opts.Now),
		mcpSites:       make(map[string]jiraMCPSite),
	}
}

func (p *JiraProvider) RateLimitStatus() RateLimitSnapshot {
	return p.limiter.Snapshot()
}

func (p *JiraProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	healthy := false
	if cred, err := p.loadCredential(ctx); err == nil && cred.Token != "" && (cred.BaseURL != "" || cred.MCPEndpoint != "") {
		healthy = true
	}
	return plugins.ProviderInfo{
		PluginID:     "conduit.jira",
		ProviderName: "jira",
		Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
		Version:      "1.0.0",
		Healthy:      healthy,
	}, nil
}

func (p *JiraProvider) ListStories(ctx context.Context, filter plugins.StoryFilter) ([]plugins.Story, error) {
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

	var clauses []string
	if pk := sanitizeJQLTerm(filter.ProjectKey); pk != "" {
		clauses = append(clauses, fmt.Sprintf(`project = "%s"`, pk))
	} else if team := sanitizeJQLTerm(filter.Team); team != "" {
		clauses = append(clauses, fmt.Sprintf(`project = "%s"`, team))
	}
	if st := sanitizeJQLTerm(filter.Status); st != "" {
		clauses = append(clauses, fmt.Sprintf(`status = "%s"`, st))
	}
	if q := sanitizeJQLTerm(filter.Query); q != "" {
		clauses = append(clauses, fmt.Sprintf(`text ~ "%s"`, q))
	}
	jql := "updated >= -365d ORDER BY updated DESC"
	if len(clauses) > 0 {
		jql = strings.Join(clauses, " AND ") + " ORDER BY updated DESC"
	}

	cred, err := p.loadCredential(ctx)
	if err != nil {
		return nil, err
	}
	if cred.MCPEndpoint != "" {
		return p.listStoriesMCP(ctx, cred, jql, limit, cacheKey)
	}
	var resp struct {
		Issues []jiraIssue `json:"issues"`
	}
	err = p.doJSON(ctx, cred, http.MethodPost, "/rest/api/3/search/jql", map[string]any{
		"jql":        jql,
		"maxResults": limit,
		"fields":     []string{"summary", "description", "status", "priority", "assignee", "labels", "project", "updated"},
	}, &resp)
	if err != nil {
		return nil, err
	}
	stories := make([]plugins.Story, 0, len(resp.Issues))
	for _, iss := range resp.Issues {
		stories = append(stories, iss.toStory(cred.BaseURL))
	}
	p.listCache.Set(cacheKey, stories)
	return stories, nil
}

func (p *JiraProvider) GetStory(ctx context.Context, storyID string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return plugins.Story{}, errors.New("jira story_id is required")
	}
	cred, err := p.loadCredential(ctx)
	if err != nil {
		return plugins.Story{}, err
	}
	if cred.MCPEndpoint != "" {
		return p.getStoryMCP(ctx, cred, id)
	}
	var iss jiraIssue
	if err := p.doJSON(ctx, cred, http.MethodGet, "/rest/api/3/issue/"+url.PathEscape(id), nil, &iss); err != nil {
		return plugins.Story{}, err
	}
	return iss.toStory(cred.BaseURL), nil
}

func (p *JiraProvider) ListComments(ctx context.Context, storyID string) ([]plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	if id == "" {
		return nil, errors.New("jira story_id is required")
	}
	cred, err := p.loadCredential(ctx)
	if err != nil {
		return nil, err
	}
	if cred.MCPEndpoint != "" {
		return p.listCommentsMCP(ctx, cred, id)
	}
	var resp struct {
		Comments []jiraComment `json:"comments"`
	}
	path := fmt.Sprintf("/rest/api/3/issue/%s/comment?maxResults=100", url.PathEscape(id))
	if err := p.doJSON(ctx, cred, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	out := make([]plugins.StoryComment, 0, len(resp.Comments))
	for _, c := range resp.Comments {
		out = append(out, c.toStoryComment(id))
	}
	return out, nil
}

func (p *JiraProvider) AddComment(ctx context.Context, storyID string, body string) (plugins.StoryComment, error) {
	id := strings.TrimSpace(storyID)
	text := strings.TrimSpace(body)
	if id == "" || text == "" {
		return plugins.StoryComment{}, errors.New("jira story_id and comment body are required")
	}
	cred, err := p.loadCredential(ctx)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	if cred.MCPEndpoint != "" {
		return p.addCommentMCP(ctx, cred, id, text)
	}
	adf := map[string]any{
		"body": map[string]any{
			"type":    "doc",
			"version": 1,
			"content": []any{
				map[string]any{
					"type": "paragraph",
					"content": []any{
						map[string]any{
							"type": "text",
							"text": text,
						},
					},
				},
			},
		},
	}
	var created jiraComment
	path := fmt.Sprintf("/rest/api/3/issue/%s/comment", url.PathEscape(id))
	if err := p.doJSON(ctx, cred, http.MethodPost, path, adf, &created); err != nil {
		return plugins.StoryComment{}, err
	}
	p.listCache.InvalidateAll()
	return created.toStoryComment(id), nil
}

func (p *JiraProvider) TransitionStory(ctx context.Context, storyID string, status string) (plugins.Story, error) {
	id := strings.TrimSpace(storyID)
	target := strings.TrimSpace(status)
	if id == "" || target == "" {
		return plugins.Story{}, errors.New("jira story_id and target status are required")
	}
	cred, err := p.loadCredential(ctx)
	if err != nil {
		return plugins.Story{}, err
	}
	if cred.MCPEndpoint != "" {
		return p.transitionStoryMCP(ctx, cred, id, target)
	}
	var trResp struct {
		Transitions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			To   struct {
				Name           string `json:"name"`
				StatusCategory struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
		} `json:"transitions"`
	}
	path := fmt.Sprintf("/rest/api/3/issue/%s/transitions", url.PathEscape(id))
	if err := p.doJSON(ctx, cred, http.MethodGet, path, nil, &trResp); err != nil {
		return plugins.Story{}, err
	}
	want := strings.ToLower(target)
	wantKind := canonicalTargetKind(target)
	matchedID := ""
	for _, tr := range trResp.Transitions {
		if strings.EqualFold(tr.Name, want) || strings.EqualFold(tr.To.Name, want) {
			matchedID = tr.ID
			break
		}
	}
	if matchedID == "" {
		for _, tr := range trResp.Transitions {
			if normalizeJiraStatusKind(tr.To.Name, tr.To.StatusCategory.Key) == wantKind {
				matchedID = tr.ID
				break
			}
		}
	}
	if matchedID == "" {
		return plugins.Story{}, fmt.Errorf("no Jira transition matches status %q", target)
	}
	if err := p.doJSON(ctx, cred, http.MethodPost, path, map[string]any{
		"transition": map[string]any{"id": matchedID},
	}, nil); err != nil {
		return plugins.Story{}, err
	}
	p.listCache.InvalidateAll()
	return p.GetStory(ctx, id)
}

func (p *JiraProvider) loadCredential(ctx context.Context) (JiraCredential, error) {
	if p.resolveCred == nil {
		return JiraCredential{}, errors.New("jira credential resolver is not configured")
	}
	cred, err := p.resolveCred(ctx)
	if err != nil {
		return JiraCredential{}, fmt.Errorf("resolve jira credential: %w", err)
	}
	cred.Token = strings.TrimSpace(cred.Token)
	if cred.Token == "" {
		return JiraCredential{}, errors.New("jira API token is empty")
	}
	cred.MCPEndpoint = strings.TrimSpace(cred.MCPEndpoint)
	if cred.MCPEndpoint != "" {
		cred.MCPEndpoint, err = validateHTTPSOrLoopback(cred.MCPEndpoint)
		if err != nil {
			return JiraCredential{}, fmt.Errorf("invalid jira MCP endpoint: %w", err)
		}
		if strings.TrimSpace(cred.BaseURL) != "" {
			if validated, verr := validateHTTPSOrLoopback(cred.BaseURL); verr == nil {
				cred.BaseURL = validated
			}
		}
		return cred, nil
	}
	if strings.TrimSpace(cred.BaseURL) == "" {
		cred.BaseURL = p.defaultBaseURL
	}
	cred.BaseURL, err = validateHTTPSOrLoopback(cred.BaseURL)
	if err != nil {
		return JiraCredential{}, fmt.Errorf("jira site URL required (store `https://your-site.atlassian.net|email@domain` as Jira account): %w", err)
	}
	return cred, nil
}

func (p *JiraProvider) doJSON(ctx context.Context, cred JiraCredential, method, path string, bodyPayload any, out any) error {
	if err := p.limiter.Acquire(); err != nil {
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
	req, err := http.NewRequestWithContext(ctx, method, cred.BaseURL+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if bodyPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(cred.Email) != "" {
		basic := base64.StdEncoding.EncodeToString([]byte(cred.Email + ":" + cred.Token))
		req.Header.Set("Authorization", "Basic "+basic)
	} else {
		req.Header.Set("Authorization", "Bearer "+cred.Token)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("jira request failed: %s", redactShortMessage(err.Error(), cred.Token))
	}
	defer resp.Body.Close()

	p.limiter.ObserveResponse(resp.StatusCode, resp.Header)

	raw, _, rerr := readBoundedBody(resp.Body)
	if rerr != nil {
		return fmt.Errorf("read jira response: %w", rerr)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return &RateLimitError{
			Provider:   "jira",
			RetryAfter: 30 * time.Second,
			Message:    redactShortMessage(string(raw), cred.Token),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("jira API status %d: %s", resp.StatusCode, redactShortMessage(string(raw), cred.Token))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decode jira response: %w", err)
		}
	}
	return nil
}

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary     string `json:"summary"`
		Description any    `json:"description"`
		Status      *struct {
			Name           string `json:"name"`
			StatusCategory *struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		Priority *struct {
			Name string `json:"name"`
		} `json:"priority"`
		Assignee *struct {
			DisplayName  string `json:"displayName"`
			EmailAddress string `json:"emailAddress"`
		} `json:"assignee"`
		Labels  []string `json:"labels"`
		Project *struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		} `json:"project"`
		Updated string `json:"updated"`
	} `json:"fields"`
}

func (i jiraIssue) toStory(baseURL string) plugins.Story {
	statusName := "Backlog"
	catKey := ""
	if i.Fields.Status != nil {
		if i.Fields.Status.Name != "" {
			statusName = i.Fields.Status.Name
		}
		if i.Fields.Status.StatusCategory != nil {
			catKey = i.Fields.Status.StatusCategory.Key
		}
	}
	statusKind := normalizeJiraStatusKind(statusName, catKey)
	assignee := ""
	if i.Fields.Assignee != nil {
		if i.Fields.Assignee.DisplayName != "" {
			assignee = i.Fields.Assignee.DisplayName
		} else {
			assignee = i.Fields.Assignee.EmailAddress
		}
	}
	team := ""
	if i.Fields.Project != nil {
		if i.Fields.Project.Key != "" {
			team = i.Fields.Project.Key
		} else {
			team = i.Fields.Project.Name
		}
	}
	var updatedAt *time.Time
	if ts, err := parseJiraTime(i.Fields.Updated); err == nil {
		updatedAt = &ts
	}
	storyKey := i.Key
	if storyKey == "" {
		storyKey = i.ID
	}
	storyURL := ""
	if baseURL != "" && storyKey != "" {
		storyURL = baseURL + "/browse/" + storyKey
	}
	return plugins.Story{
		ID:          storyKey,
		Key:         storyKey,
		Title:       i.Fields.Summary,
		Description: extractADFText(i.Fields.Description),
		Status:      statusName,
		StatusKind:  statusKind,
		Priority:    mapJiraPriority(i.Fields.Priority),
		Assignee:    assignee,
		Team:        team,
		URL:         storyURL,
		Labels:      i.Fields.Labels,
		Metadata: map[string]string{
			"provider": "jira",
			"jira_id":  i.ID,
		},
		UpdatedAt: updatedAt,
	}
}

type jiraComment struct {
	ID      string `json:"id"`
	Body    any    `json:"body"`
	Created string `json:"created"`
	Author  *struct {
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	} `json:"author"`
}

func (c jiraComment) toStoryComment(storyID string) plugins.StoryComment {
	author := "Jira User"
	if c.Author != nil {
		if c.Author.DisplayName != "" {
			author = c.Author.DisplayName
		} else if c.Author.EmailAddress != "" {
			author = c.Author.EmailAddress
		}
	}
	ts, _ := parseJiraTime(c.Created)
	return plugins.StoryComment{
		ID:        c.ID,
		StoryID:   storyID,
		Author:    author,
		Body:      extractADFText(c.Body),
		CreatedAt: ts,
	}
}

func normalizeJiraStatusKind(name, categoryKey string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(lower, "review") || strings.Contains(lower, "qa") {
		return "in_review"
	}
	switch strings.ToLower(strings.TrimSpace(categoryKey)) {
	case "done":
		return "done"
	case "indeterminate":
		return "in_progress"
	default:
		if strings.Contains(lower, "done") || strings.Contains(lower, "closed") {
			return "done"
		}
		if strings.Contains(lower, "progress") {
			return "in_progress"
		}
		return "backlog"
	}
}

func mapJiraPriority(p *struct {
	Name string `json:"name"`
}) int {
	if p == nil {
		return 3
	}
	switch strings.ToLower(strings.TrimSpace(p.Name)) {
	case "highest", "blocker", "critical", "urgent":
		return 1
	case "high":
		return 2
	case "low", "lowest", "trivial":
		return 4
	default:
		return 3
	}
}

func parseJiraTime(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000-0700"} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized jira time %q", raw)
}

func sanitizeJQLTerm(s string) string {
	trimmed := strings.TrimSpace(s)
	trimmed = strings.ReplaceAll(trimmed, `"`, "")
	trimmed = strings.ReplaceAll(trimmed, `\`, "")
	return trimmed
}

// extractADFText converts Atlassian Document Format JSON (or plain strings)
// into clean readable text/markdown for Conduit's unified Story Viewer.
func extractADFText(node any) string {
	switch v := node.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		var parts []string
		nodeType, _ := v["type"].(string)
		if text, ok := v["text"].(string); ok {
			return text
		}
		if nodeType == "hardBreak" {
			return "\n"
		}
		if content, ok := v["content"].([]any); ok {
			for _, child := range content {
				s := extractADFText(child)
				if s != "" {
					parts = append(parts, s)
				}
			}
		}
		sep := ""
		switch nodeType {
		case "doc", "blockquote", "bulletList", "orderedList":
			sep = "\n\n"
		case "listItem":
			return "- " + strings.Join(parts, "")
		case "codeBlock":
			return "```\n" + strings.Join(parts, "") + "\n```"
		case "heading":
			return "## " + strings.Join(parts, "")
		}
		return strings.TrimSpace(strings.Join(parts, sep))
	default:
		return ""
	}
}

func (p *JiraProvider) resolveMCPSite(ctx context.Context, cred JiraCredential) (jiraMCPSite, error) {
	sum := sha256.Sum256([]byte(cred.MCPEndpoint + "\x00" + cred.Token))
	cacheKey := hex.EncodeToString(sum[:8])
	var cached jiraMCPSite
	var found bool
	_ = lockscope.WithMutexLock(&p.siteMu, func() error {
		cached, found = p.mcpSites[cacheKey]
		return nil
	})
	if found && cached.CloudID != "" {
		return cached, nil
	}

	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "getAccessibleAtlassianResources", map[string]any{})
	if err != nil {
		return jiraMCPSite{}, fmt.Errorf("discover Atlassian cloud site via MCP: %w", err)
	}
	raw := []byte(strings.TrimSpace(res.Text))
	if len(raw) == 0 {
		raw = res.StructuredContent
	}
	var resources []struct {
		ID     string   `json:"id"`
		URL    string   `json:"url"`
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := json.Unmarshal(raw, &resources); err != nil {
		return jiraMCPSite{}, fmt.Errorf("decode Atlassian accessible resources: %w", err)
	}
	if len(resources) == 0 {
		return jiraMCPSite{}, errors.New("no accessible Atlassian Jira sites returned for this account")
	}
	chosen := resources[0]
	for _, r := range resources {
		for _, sc := range r.Scopes {
			if strings.Contains(strings.ToLower(sc), "jira") {
				chosen = r
				break
			}
		}
	}
	site := jiraMCPSite{
		CloudID: strings.TrimSpace(chosen.ID),
		SiteURL: strings.TrimRight(strings.TrimSpace(chosen.URL), "/"),
	}
	if site.CloudID == "" {
		return jiraMCPSite{}, errors.New("atlassian MCP returned empty cloudId")
	}
	_ = lockscope.WithMutexLock(&p.siteMu, func() error {
		if p.mcpSites == nil {
			p.mcpSites = make(map[string]jiraMCPSite)
		}
		p.mcpSites[cacheKey] = site
		return nil
	})
	return site, nil
}

func decodeJiraMCPPayload(res MCPToolCallResult, out any) error {
	raw := bytes.TrimSpace([]byte(res.Text))
	if len(raw) == 0 {
		raw = bytes.TrimSpace(res.StructuredContent)
	}
	if len(raw) == 0 {
		return errors.New("empty jira MCP tool response")
	}
	return json.Unmarshal(raw, out)
}

func (p *JiraProvider) listStoriesMCP(
	ctx context.Context,
	cred JiraCredential,
	jql string,
	limit int,
	cacheKey string,
) ([]plugins.Story, error) {
	if err := p.limiter.Acquire(); err != nil {
		return nil, err
	}
	site, err := p.resolveMCPSite(ctx, cred)
	if err != nil {
		return nil, err
	}
	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "searchJiraIssuesUsingJql", map[string]any{
		"cloudId":    site.CloudID,
		"jql":        jql,
		"maxResults": limit,
		"fields":     []string{"summary", "description", "status", "priority", "assignee", "labels", "project", "updated"},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Issues []jiraIssue `json:"issues"`
	}
	if err := decodeJiraMCPPayload(res, &payload); err != nil {
		return nil, fmt.Errorf("decode jira MCP issues: %w", err)
	}
	baseURL := site.SiteURL
	if baseURL == "" {
		baseURL = cred.BaseURL
	}
	stories := make([]plugins.Story, 0, len(payload.Issues))
	for _, iss := range payload.Issues {
		stories = append(stories, iss.toStory(baseURL))
	}
	p.listCache.Set(cacheKey, stories)
	return stories, nil
}

func (p *JiraProvider) getStoryMCP(ctx context.Context, cred JiraCredential, id string) (plugins.Story, error) {
	if err := p.limiter.Acquire(); err != nil {
		return plugins.Story{}, err
	}
	site, err := p.resolveMCPSite(ctx, cred)
	if err != nil {
		return plugins.Story{}, err
	}
	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "getJiraIssue", map[string]any{
		"cloudId":      site.CloudID,
		"issueIdOrKey": id,
	})
	if err != nil {
		return plugins.Story{}, err
	}
	var iss jiraIssue
	if err := decodeJiraMCPPayload(res, &iss); err != nil {
		return plugins.Story{}, fmt.Errorf("decode jira MCP issue: %w", err)
	}
	baseURL := site.SiteURL
	if baseURL == "" {
		baseURL = cred.BaseURL
	}
	return iss.toStory(baseURL), nil
}

func (p *JiraProvider) listCommentsMCP(ctx context.Context, cred JiraCredential, id string) ([]plugins.StoryComment, error) {
	if err := p.limiter.Acquire(); err != nil {
		return nil, err
	}
	site, err := p.resolveMCPSite(ctx, cred)
	if err != nil {
		return nil, err
	}
	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "getJiraIssue", map[string]any{
		"cloudId":      site.CloudID,
		"issueIdOrKey": id,
		"fields":       []string{"comment"},
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Fields struct {
			Comment struct {
				Comments []jiraComment `json:"comments"`
			} `json:"comment"`
		} `json:"fields"`
	}
	if err := decodeJiraMCPPayload(res, &payload); err != nil {
		return nil, fmt.Errorf("decode jira MCP comments: %w", err)
	}
	out := make([]plugins.StoryComment, 0, len(payload.Fields.Comment.Comments))
	for _, c := range payload.Fields.Comment.Comments {
		out = append(out, c.toStoryComment(id))
	}
	return out, nil
}

func (p *JiraProvider) addCommentMCP(ctx context.Context, cred JiraCredential, id, text string) (plugins.StoryComment, error) {
	if err := p.limiter.Acquire(); err != nil {
		return plugins.StoryComment{}, err
	}
	site, err := p.resolveMCPSite(ctx, cred)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "addCommentToJiraIssue", map[string]any{
		"cloudId":      site.CloudID,
		"issueIdOrKey": id,
		"commentBody":  text,
	})
	if err != nil {
		return plugins.StoryComment{}, err
	}
	p.listCache.InvalidateAll()
	var created jiraComment
	if decodeJiraMCPPayload(res, &created) == nil && (created.ID != "" || created.Body != nil) {
		return created.toStoryComment(id), nil
	}
	return plugins.StoryComment{
		StoryID:   id,
		Author:    "Jira User",
		Body:      text,
		CreatedAt: time.Now().UTC(),
	}, nil
}

func (p *JiraProvider) transitionStoryMCP(ctx context.Context, cred JiraCredential, id, target string) (plugins.Story, error) {
	if err := p.limiter.Acquire(); err != nil {
		return plugins.Story{}, err
	}
	site, err := p.resolveMCPSite(ctx, cred)
	if err != nil {
		return plugins.Story{}, err
	}
	res, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "getTransitionsForJiraIssue", map[string]any{
		"cloudId":      site.CloudID,
		"issueIdOrKey": id,
	})
	if err != nil {
		return plugins.Story{}, err
	}
	var trResp struct {
		Transitions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			To   struct {
				Name           string `json:"name"`
				StatusCategory struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
		} `json:"transitions"`
	}
	if err := decodeJiraMCPPayload(res, &trResp); err != nil {
		return plugins.Story{}, fmt.Errorf("decode jira MCP transitions: %w", err)
	}
	want := strings.ToLower(target)
	wantKind := canonicalTargetKind(target)
	matchedID := ""
	for _, tr := range trResp.Transitions {
		if strings.EqualFold(tr.Name, want) || strings.EqualFold(tr.To.Name, want) {
			matchedID = tr.ID
			break
		}
	}
	if matchedID == "" {
		for _, tr := range trResp.Transitions {
			if normalizeJiraStatusKind(tr.To.Name, tr.To.StatusCategory.Key) == wantKind {
				matchedID = tr.ID
				break
			}
		}
	}
	if matchedID == "" {
		return plugins.Story{}, fmt.Errorf("no Jira transition matches status %q", target)
	}
	if _, err := p.mcp.CallTool(ctx, cred.MCPEndpoint, cred.Token, "transitionJiraIssue", map[string]any{
		"cloudId":      site.CloudID,
		"issueIdOrKey": id,
		"transition":   map[string]any{"id": matchedID},
	}); err != nil {
		return plugins.Story{}, err
	}
	p.listCache.InvalidateAll()
	return p.getStoryMCP(ctx, cred, id)
}

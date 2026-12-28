package githostinfra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const (
	defaultGitHubAPIBase = "https://api.github.com"
	maxAPIResponseBytes  = 2 * 1024 * 1024
	maxCILogExcerptBytes = 4096
)

// TokenResolver retrieves a scoped credential token on demand without storing
// secrets in memory across calls.
type TokenResolver func(ctx context.Context) (string, error)

// ProviderOptions configures an official GitHub or GitLab GitHostProvider.
type ProviderOptions struct {
	BaseURL       string
	HTTPClient    *http.Client
	ResolveToken  TokenResolver
	Redactor      redaction.Redactor
	MaxLogExcerpt int
}

// GitHubProvider implements plugins.GitHostProvider and plugins.PullRequestUpdater
// against the GitHub REST API v3.
type GitHubProvider struct {
	baseURL       string
	client        *http.Client
	resolveToken  TokenResolver
	redactor      redaction.Redactor
	maxLogExcerpt int
}

var (
	_ plugins.GitHostProvider    = (*GitHubProvider)(nil)
	_ plugins.PullRequestUpdater = (*GitHubProvider)(nil)
)

// NewGitHubProvider constructs an official GitHub GitHostProvider.
func NewGitHubProvider(opts ProviderOptions) *GitHubProvider {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultGitHubAPIBase
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	red := opts.Redactor
	if red == nil {
		red = redaction.Policy{}
	}
	maxLog := opts.MaxLogExcerpt
	if maxLog <= 0 {
		maxLog = maxCILogExcerptBytes
	}
	return &GitHubProvider{
		baseURL:       base,
		client:        client,
		resolveToken:  opts.ResolveToken,
		redactor:      red,
		maxLogExcerpt: maxLog,
	}
}

func (g *GitHubProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	info := plugins.ProviderInfo{
		PluginID:     "conduit.github",
		ProviderName: "GitHub",
		Capabilities: []plugins.ProviderCapability{plugins.CapabilityGitHost},
		Version:      "1.0.0",
	}
	token, err := g.token(ctx)
	if err != nil || token == "" {
		return info, err
	}
	info.Healthy = true
	return info, nil
}

func (g *GitHubProvider) ListPullRequests(ctx context.Context, filter plugins.PullRequestFilter) ([]plugins.PullRequest, error) {
	owner, repo, err := splitGitHubRepo(filter.Repo)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	state := strings.ToLower(strings.TrimSpace(filter.State))
	switch state {
	case "", "open":
		q.Set("state", "open")
	case "closed", "all":
		q.Set("state", state)
	default:
		q.Set("state", "all")
	}
	if branch := strings.TrimSpace(filter.Branch); branch != "" {
		if strings.Contains(branch, ":") {
			q.Set("head", branch)
		} else {
			q.Set("head", owner+":"+branch)
		}
	}
	limit := filter.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q.Set("per_page", strconv.Itoa(limit))

	path := fmt.Sprintf("/repos/%s/%s/pulls?%s", url.PathEscape(owner), url.PathEscape(repo), q.Encode())
	var raw []githubPR
	if err := g.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]plugins.PullRequest, 0, len(raw))
	for _, item := range raw {
		out = append(out, item.toDomain(filter.Repo))
	}
	return out, nil
}

func (g *GitHubProvider) GetPullRequest(ctx context.Context, repoName string, number int) (plugins.PullRequest, error) {
	owner, repo, err := splitGitHubRepo(repoName)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if number <= 0 {
		return plugins.PullRequest{}, errors.New("pull request number must be positive")
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
	var raw githubPR
	if err := g.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return plugins.PullRequest{}, err
	}
	pr := raw.toDomain(repoName)
	if pr.HeadSHA != "" {
		if ci, ciErr := g.GetCIStatus(ctx, repoName, pr.HeadSHA); ciErr == nil && ci.Overall != "" {
			pr.CIState = ci.Overall
		}
	}
	return pr, nil
}

func (g *GitHubProvider) ListReviewComments(ctx context.Context, repoName string, number int) ([]plugins.ReviewComment, error) {
	owner, repo, err := splitGitHubRepo(repoName)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("pull request number must be positive")
	}

	var inlineRaw []githubReviewComment
	inlinePath := fmt.Sprintf("/repos/%s/%s/pulls/%d/comments?per_page=100", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := g.doJSON(ctx, http.MethodGet, inlinePath, nil, &inlineRaw); err != nil {
		return nil, err
	}

	var issueRaw []githubIssueComment
	issuePath := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=100", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := g.doJSON(ctx, http.MethodGet, issuePath, nil, &issueRaw); err != nil {
		return nil, fmt.Errorf("list issue comments: %w", err)
	}

	comments := make([]plugins.ReviewComment, 0, len(inlineRaw)+len(issueRaw))
	for _, c := range inlineRaw {
		line := c.Line
		if line == 0 {
			line = c.OriginalLine
		}
		discID := strconv.FormatInt(c.ID, 10)
		if c.InReplyToID > 0 {
			discID = strconv.FormatInt(c.InReplyToID, 10)
		}
		comments = append(comments, plugins.ReviewComment{
			ID:           "review:" + strconv.FormatInt(c.ID, 10),
			DiscussionID: "review:" + discID,
			Author:       c.User.Login,
			Path:         c.Path,
			Line:         line,
			Body:         c.Body,
			CreatedAt:    c.CreatedAt,
			URL:          c.HTMLURL,
		})
	}
	for _, c := range issueRaw {
		comments = append(comments, plugins.ReviewComment{
			ID:        "issue:" + strconv.FormatInt(c.ID, 10),
			Author:    c.User.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
			URL:       c.HTMLURL,
		})
	}
	sort.Slice(comments, func(i, j int) bool {
		return comments[i].CreatedAt.Before(comments[j].CreatedAt)
	})
	return comments, nil
}

func (g *GitHubProvider) ReplyReviewComment(ctx context.Context, repoName string, number int, commentID string, body string) (plugins.ReviewComment, error) {
	owner, repo, err := splitGitHubRepo(repoName)
	if err != nil {
		return plugins.ReviewComment{}, err
	}
	if number <= 0 {
		return plugins.ReviewComment{}, errors.New("pull request number must be positive")
	}
	cleanBody := strings.TrimSpace(body)
	if cleanBody == "" {
		return plugins.ReviewComment{}, errors.New("comment body is required")
	}

	cid := strings.TrimSpace(commentID)
	if strings.HasPrefix(cid, "review:") {
		rawID := strings.TrimPrefix(cid, "review:")
		if _, parseErr := strconv.ParseInt(rawID, 10, 64); parseErr == nil {
			path := fmt.Sprintf("/repos/%s/%s/pulls/%d/comments/%s/replies",
				url.PathEscape(owner), url.PathEscape(repo), number, url.PathEscape(rawID))
			var created githubReviewComment
			if err := g.doJSON(ctx, http.MethodPost, path, map[string]any{"body": cleanBody}, &created); err != nil {
				return plugins.ReviewComment{}, err
			}
			line := created.Line
			if line == 0 {
				line = created.OriginalLine
			}
			return plugins.ReviewComment{
				ID:           "review:" + strconv.FormatInt(created.ID, 10),
				DiscussionID: cid,
				Author:       created.User.Login,
				Path:         created.Path,
				Line:         line,
				Body:         created.Body,
				CreatedAt:    created.CreatedAt,
				URL:          created.HTMLURL,
			}, nil
		}
	}

	// Numeric ID without prefix is also treated as an inline review comment reply.
	if cid != "" && !strings.HasPrefix(cid, "issue:") {
		if _, parseErr := strconv.ParseInt(cid, 10, 64); parseErr == nil {
			path := fmt.Sprintf("/repos/%s/%s/pulls/%d/comments/%s/replies",
				url.PathEscape(owner), url.PathEscape(repo), number, url.PathEscape(cid))
			var created githubReviewComment
			if err := g.doJSON(ctx, http.MethodPost, path, map[string]any{"body": cleanBody}, &created); err != nil {
				return plugins.ReviewComment{}, err
			}
			return plugins.ReviewComment{
				ID:           "review:" + strconv.FormatInt(created.ID, 10),
				DiscussionID: "review:" + cid,
				Author:       created.User.Login,
				Path:         created.Path,
				Line:         created.Line,
				Body:         created.Body,
				CreatedAt:    created.CreatedAt,
				URL:          created.HTMLURL,
			}, nil
		}
	}

	// General PR conversation comment.
	path := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", url.PathEscape(owner), url.PathEscape(repo), number)
	var created githubIssueComment
	if err := g.doJSON(ctx, http.MethodPost, path, map[string]any{"body": cleanBody}, &created); err != nil {
		return plugins.ReviewComment{}, err
	}
	return plugins.ReviewComment{
		ID:        "issue:" + strconv.FormatInt(created.ID, 10),
		Author:    created.User.Login,
		Body:      created.Body,
		CreatedAt: created.CreatedAt,
		URL:       created.HTMLURL,
	}, nil
}

func (g *GitHubProvider) GetCIStatus(ctx context.Context, repoName string, ref string) (plugins.CIStatus, error) {
	owner, repo, err := splitGitHubRepo(repoName)
	if err != nil {
		return plugins.CIStatus{}, err
	}
	cleanRef := strings.TrimSpace(ref)
	if cleanRef == "" {
		return plugins.CIStatus{}, errors.New("ref is required for CI status")
	}

	const maxPages = 5
	const perPage = 100
	var allRuns []githubCheckRun
	var checkErr error
	partial := false
	var warnings []string

	for page := 1; page <= maxPages; page++ {
		var pageResp struct {
			TotalCount int              `json:"total_count"`
			CheckRuns  []githubCheckRun `json:"check_runs"`
		}
		checkPath := fmt.Sprintf("/repos/%s/%s/commits/%s/check-runs?per_page=%d&page=%d",
			url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(cleanRef), perPage, page)
		if err := g.doJSON(ctx, http.MethodGet, checkPath, nil, &pageResp); err != nil {
			checkErr = err
			if page > 1 {
				partial = true
				warnings = append(warnings, "check-runs pagination incomplete: "+err.Error())
			}
			break
		}
		allRuns = append(allRuns, pageResp.CheckRuns...)
		if len(pageResp.CheckRuns) < perPage || (pageResp.TotalCount > 0 && len(allRuns) >= pageResp.TotalCount) {
			break
		}
		if page == maxPages {
			partial = true
			warnings = append(warnings, fmt.Sprintf("check-runs truncated at %d entries", len(allRuns)))
		}
	}

	var combinedResp githubCombinedStatus
	statusPath := fmt.Sprintf("/repos/%s/%s/commits/%s/status",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(cleanRef))
	statusErr := g.doJSON(ctx, http.MethodGet, statusPath, nil, &combinedResp)

	if checkErr != nil && statusErr != nil {
		return plugins.CIStatus{}, checkErr
	}
	if checkErr != nil {
		partial = true
		warnings = append(warnings, "check-runs unavailable: "+checkErr.Error())
	}
	if statusErr != nil {
		partial = true
		warnings = append(warnings, "commit status unavailable: "+statusErr.Error())
	}

	checks := make([]plugins.CICheck, 0, len(allRuns)+len(combinedResp.Statuses))
	failedLogsFetched := 0
	for _, run := range allRuns {
		chk := plugins.CICheck{
			Name:       run.Name,
			Status:     normalizeCheckStatus(run.Status),
			Conclusion: normalizeCheckConclusion(run.Conclusion),
			DetailsURL: run.HTMLURL,
		}
		if run.Output.Summary != "" {
			chk.LogExcerpt = g.redactTail(run.Output.Summary)
		}
		if isFailedConclusion(chk.Conclusion) && run.ID > 0 && failedLogsFetched < 3 {
			if logText, lerr := g.fetchJobLog(ctx, owner, repo, run.ID); lerr == nil && logText != "" {
				chk.LogExcerpt = g.redactTail(logText)
				failedLogsFetched++
			}
		}
		checks = append(checks, chk)
	}
	for _, st := range combinedResp.Statuses {
		checks = append(checks, plugins.CICheck{
			Name:       st.Context,
			Status:     normalizeCommitStatus(st.State),
			Conclusion: normalizeCommitConclusion(st.State),
			DetailsURL: st.TargetURL,
			LogExcerpt: g.redactTail(st.Description),
		})
	}

	overall := aggregateCIState(checks, combinedResp.State, partial)
	return plugins.CIStatus{
		Repo:    repoName,
		Ref:     cleanRef,
		Overall: overall,
		Partial: partial,
		Warning: strings.Join(warnings, "; "),
		Checks:  checks,
	}, nil
}

func (g *GitHubProvider) CreatePullRequest(ctx context.Context, req plugins.CreatePullRequestRequest) (plugins.PullRequest, error) {
	owner, repo, err := splitGitHubRepo(req.Repo)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.HeadBranch) == "" || strings.TrimSpace(req.BaseBranch) == "" {
		return plugins.PullRequest{}, errors.New("title, head_branch, and base_branch are required")
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo))
	payload := map[string]any{
		"title": strings.TrimSpace(req.Title),
		"body":  req.Body,
		"head":  strings.TrimSpace(req.HeadBranch),
		"base":  strings.TrimSpace(req.BaseBranch),
		"draft": req.Draft,
	}
	var created githubPR
	if err := g.doJSON(ctx, http.MethodPost, path, payload, &created); err != nil {
		return plugins.PullRequest{}, err
	}
	return created.toDomain(req.Repo), nil
}

func (g *GitHubProvider) UpdatePullRequest(ctx context.Context, req plugins.UpdatePullRequestRequest) (plugins.PullRequest, error) {
	owner, repo, err := splitGitHubRepo(req.Repo)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if req.Number <= 0 {
		return plugins.PullRequest{}, errors.New("pull request number must be positive")
	}
	payload := map[string]any{}
	if strings.TrimSpace(req.Title) != "" {
		payload["title"] = strings.TrimSpace(req.Title)
	}
	if req.Body != nil {
		payload["body"] = *req.Body
	}
	if strings.TrimSpace(req.BaseBranch) != "" {
		payload["base"] = strings.TrimSpace(req.BaseBranch)
	}
	if strings.TrimSpace(req.State) != "" {
		payload["state"] = strings.TrimSpace(req.State)
	}
	if req.Draft != nil {
		payload["draft"] = *req.Draft
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), req.Number)
	var updated githubPR
	if err := g.doJSON(ctx, http.MethodPatch, path, payload, &updated); err != nil {
		return plugins.PullRequest{}, err
	}
	return updated.toDomain(req.Repo), nil
}

// MergePullRequest enforces Spec 020's hard human-only merge invariant BEFORE
// sending any HTTP request to GitHub.
func (g *GitHubProvider) MergePullRequest(ctx context.Context, req plugins.MergePullRequestRequest) (plugins.MergeResult, error) {
	if err := rules.DecideMergeAuthorization(req); err != nil {
		return plugins.MergeResult{}, err
	}
	owner, repo, err := splitGitHubRepo(req.Repo)
	if err != nil {
		return plugins.MergeResult{}, err
	}
	method := strings.ToLower(strings.TrimSpace(req.Method))
	if method == "" {
		method = "squash"
	}
	payload := map[string]any{
		"merge_method": method,
	}
	if strings.TrimSpace(req.CommitTitle) != "" {
		payload["commit_title"] = strings.TrimSpace(req.CommitTitle)
	}
	if strings.TrimSpace(req.HeadSHA) != "" {
		payload["sha"] = strings.TrimSpace(req.HeadSHA)
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", url.PathEscape(owner), url.PathEscape(repo), req.Number)
	var res struct {
		Merged  bool   `json:"merged"`
		SHA     string `json:"sha"`
		Message string `json:"message"`
	}
	if err := g.doJSON(ctx, http.MethodPut, path, payload, &res); err != nil {
		return plugins.MergeResult{}, err
	}
	return plugins.MergeResult{
		Merged:  res.Merged,
		SHA:     res.SHA,
		Message: res.Message,
	}, nil
}

func (g *GitHubProvider) fetchJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error) {
	path := fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs", url.PathEscape(owner), url.PathEscape(repo), jobID)
	raw, err := g.doRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (g *GitHubProvider) token(ctx context.Context) (string, error) {
	if g.resolveToken == nil {
		return "", errors.New("github credential resolver unavailable")
	}
	tok, err := g.resolveToken(ctx)
	if err != nil {
		return "", err
	}
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", errors.New("github token not configured")
	}
	return tok, nil
}

func (g *GitHubProvider) doJSON(ctx context.Context, method, path string, body any, out any) error {
	raw, err := g.doRaw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode github response: %w", err)
	}
	return nil
}

func (g *GitHubProvider) doRaw(ctx context.Context, method, path string, body any) ([]byte, error) {
	token, err := g.token(ctx)
	if err != nil {
		return nil, err
	}
	var bodyReader io.Reader
	if body != nil {
		encoded, merr := json.Marshal(body)
		if merr != nil {
			return nil, fmt.Errorf("encode github request: %w", merr)
		}
		bodyReader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "conduit-githost/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, g.redactError(err)
	}
	defer resp.Body.Close()

	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes))
	if rerr != nil {
		return nil, fmt.Errorf("read github response: %w", rerr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var ghErr struct {
			Message string            `json:"message"`
			Errors  []json.RawMessage `json:"errors"`
		}
		_ = json.Unmarshal(raw, &ghErr)
		msg := strings.TrimSpace(ghErr.Message)
		if details := formatGitHubErrorDetails(ghErr.Errors); details != "" {
			if msg != "" {
				msg = fmt.Sprintf("%s (%s)", msg, details)
			} else {
				msg = details
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		msg = redactShortMessage(g.redactor, msg, 400)
		return nil, fmt.Errorf("github api %s %s failed (%d): %s", method, path, resp.StatusCode, msg)
	}
	return raw, nil
}

func formatGitHubErrorDetails(rawErrors []json.RawMessage) string {
	if len(rawErrors) == 0 {
		return ""
	}
	parts := make([]string, 0, len(rawErrors))
	for _, item := range rawErrors {
		var obj struct {
			Resource string `json:"resource"`
			Field    string `json:"field"`
			Code     string `json:"code"`
			Message  string `json:"message"`
		}
		if err := json.Unmarshal(item, &obj); err == nil {
			detail := strings.TrimSpace(obj.Message)
			if detail == "" {
				switch {
				case obj.Field != "" && obj.Code != "":
					detail = obj.Field + ": " + obj.Code
				case obj.Field != "":
					detail = obj.Field
				case obj.Code != "":
					detail = obj.Code
				}
			} else if obj.Field != "" && !strings.Contains(strings.ToLower(detail), strings.ToLower(obj.Field)) {
				detail = obj.Field + ": " + detail
			}
			if detail != "" {
				parts = append(parts, detail)
			}
			continue
		}
		var plain string
		if err := json.Unmarshal(item, &plain); err == nil && strings.TrimSpace(plain) != "" {
			parts = append(parts, strings.TrimSpace(plain))
		}
	}
	return strings.Join(parts, "; ")
}

func (g *GitHubProvider) redactTail(raw string) string {
	return redactThenTail(g.redactor, raw, g.maxLogExcerpt)
}

func (g *GitHubProvider) redactError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(g.redactor.Redact(err.Error()).Text)
}

func splitGitHubRepo(repo string) (string, string, error) {
	parts := strings.Split(strings.Trim(strings.TrimSpace(repo), "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid github repo %q (expected owner/repo)", repo)
	}
	return parts[0], parts[1], nil
}

type githubUser struct {
	Login string `json:"login"`
}

type githubBranchRef struct {
	Ref string `json:"ref"`
	SHA string `json:"sha"`
}

type githubPR struct {
	ID             int64           `json:"id"`
	Number         int             `json:"number"`
	Title          string          `json:"title"`
	Body           string          `json:"body"`
	State          string          `json:"state"`
	Draft          bool            `json:"draft"`
	Merged         bool            `json:"merged"`
	MergedAt       *time.Time      `json:"merged_at"`
	Mergeable      *bool           `json:"mergeable"`
	MergeableState string          `json:"mergeable_state"`
	HTMLURL        string          `json:"html_url"`
	User           githubUser      `json:"user"`
	Head           githubBranchRef `json:"head"`
	Base           githubBranchRef `json:"base"`
	UpdatedAt      *time.Time      `json:"updated_at"`
}

func (p githubPR) toDomain(repo string) plugins.PullRequest {
	state := strings.ToLower(strings.TrimSpace(p.State))
	if p.Merged || p.MergedAt != nil {
		state = "merged"
	} else if p.Draft && state == "open" {
		state = "draft"
	}
	hasConflicts := strings.EqualFold(p.MergeableState, "dirty")
	if !hasConflicts && p.Mergeable != nil && !*p.Mergeable && state != "merged" && state != "closed" {
		hasConflicts = true
	}
	return plugins.PullRequest{
		ID:           strconv.FormatInt(p.ID, 10),
		Number:       p.Number,
		Repo:         repo,
		Title:        p.Title,
		Body:         p.Body,
		State:        state,
		Draft:        p.Draft,
		HeadBranch:   p.Head.Ref,
		HeadSHA:      p.Head.SHA,
		BaseBranch:   p.Base.Ref,
		Author:       p.User.Login,
		URL:          p.HTMLURL,
		Mergeable:    p.Mergeable,
		HasConflicts: hasConflicts,
		UpdatedAt:    p.UpdatedAt,
	}
}

type githubReviewComment struct {
	ID           int64      `json:"id"`
	InReplyToID  int64      `json:"in_reply_to_id"`
	Path         string     `json:"path"`
	Line         int        `json:"line"`
	OriginalLine int        `json:"original_line"`
	Body         string     `json:"body"`
	HTMLURL      string     `json:"html_url"`
	User         githubUser `json:"user"`
	CreatedAt    time.Time  `json:"created_at"`
}

type githubIssueComment struct {
	ID        int64      `json:"id"`
	Body      string     `json:"body"`
	HTMLURL   string     `json:"html_url"`
	User      githubUser `json:"user"`
	CreatedAt time.Time  `json:"created_at"`
}

type githubCheckRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
	Output     struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
	} `json:"output"`
}

type githubCombinedStatus struct {
	State    string `json:"state"`
	Statuses []struct {
		Context     string `json:"context"`
		State       string `json:"state"`
		Description string `json:"description"`
		TargetURL   string `json:"target_url"`
	} `json:"statuses"`
}

func normalizeCheckStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "completed":
		return "completed"
	case "in_progress", "running":
		return "in_progress"
	case "queued", "pending", "created", "waiting_for_resource", "preparing":
		return "queued"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func normalizeCheckConclusion(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "success":
		return "success"
	case "failure", "failed", "timed_out", "action_required", "startup_failure":
		return "failure"
	case "cancelled", "canceled":
		return "cancelled"
	case "skipped", "neutral":
		return "neutral"
	default:
		return strings.ToLower(strings.TrimSpace(c))
	}
}

func normalizeCommitStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "pending":
		return "in_progress"
	default:
		return "completed"
	}
}

func normalizeCommitConclusion(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "success":
		return "success"
	case "failure", "error":
		return "failure"
	case "pending":
		return ""
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func isFailedConclusion(c string) bool {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "failure", "failed", "timed_out", "action_required", "error":
		return true
	default:
		return false
	}
}

func normalizeOverallFallback(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "passing", "success":
		return "passing"
	case "failing", "failure", "error", "failed", "canceled", "cancelled":
		return "failing"
	case "pending", "running", "queued", "created":
		return "pending"
	default:
		return "unknown"
	}
}

func aggregateCIState(checks []plugins.CICheck, authoritativeState string, partial bool) string {
	auth := normalizeOverallFallback(authoritativeState)
	if auth == "failing" {
		return "failing"
	}
	if len(checks) == 0 {
		return auth
	}
	hasPending := false
	hasSuccess := false
	for _, chk := range checks {
		if isFailedConclusion(chk.Conclusion) {
			return "failing"
		}
		if chk.Status != "completed" || chk.Conclusion == "" {
			hasPending = true
			continue
		}
		if chk.Conclusion == "success" || chk.Conclusion == "neutral" {
			hasSuccess = true
		}
	}
	if hasPending || auth == "pending" {
		return "pending"
	}
	// Never report passing when pagination/sub-requests were incomplete and no
	// authoritative passing state confirmed all jobs succeeded.
	if partial && auth != "passing" {
		return "unknown"
	}
	if hasSuccess {
		return "passing"
	}
	return auth
}

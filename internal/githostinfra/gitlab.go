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

const defaultGitLabAPIBase = "https://gitlab.com/api/v4"

// GitLabProvider implements plugins.GitHostProvider and plugins.PullRequestUpdater
// against the GitLab REST API v4.
type GitLabProvider struct {
	baseURL       string
	client        *http.Client
	resolveToken  TokenResolver
	redactor      redaction.Redactor
	maxLogExcerpt int
}

var (
	_ plugins.GitHostProvider    = (*GitLabProvider)(nil)
	_ plugins.PullRequestUpdater = (*GitLabProvider)(nil)
)

// NewGitLabProvider constructs an official GitLab GitHostProvider.
func NewGitLabProvider(opts ProviderOptions) *GitLabProvider {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultGitLabAPIBase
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
	return &GitLabProvider{
		baseURL:       base,
		client:        client,
		resolveToken:  opts.ResolveToken,
		redactor:      red,
		maxLogExcerpt: maxLog,
	}
}

func (g *GitLabProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	info := plugins.ProviderInfo{
		PluginID:     "conduit.gitlab",
		ProviderName: "GitLab",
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

func (g *GitLabProvider) ListPullRequests(ctx context.Context, filter plugins.PullRequestFilter) ([]plugins.PullRequest, error) {
	projectPath, err := encodeGitLabProject(filter.Repo)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	switch strings.ToLower(strings.TrimSpace(filter.State)) {
	case "", "open":
		q.Set("state", "opened")
	case "closed":
		q.Set("state", "closed")
	case "merged":
		q.Set("state", "merged")
	default:
		q.Set("state", "all")
	}
	if branch := strings.TrimSpace(filter.Branch); branch != "" {
		q.Set("source_branch", branch)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q.Set("per_page", strconv.Itoa(limit))

	path := fmt.Sprintf("/projects/%s/merge_requests?%s", projectPath, q.Encode())
	var raw []gitlabMR
	if err := g.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]plugins.PullRequest, 0, len(raw))
	for _, mr := range raw {
		out = append(out, mr.toDomain(filter.Repo))
	}
	return out, nil
}

func (g *GitLabProvider) GetPullRequest(ctx context.Context, repo string, number int) (plugins.PullRequest, error) {
	projectPath, err := encodeGitLabProject(repo)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if number <= 0 {
		return plugins.PullRequest{}, errors.New("merge request iid must be positive")
	}
	path := fmt.Sprintf("/projects/%s/merge_requests/%d", projectPath, number)
	var raw gitlabMR
	if err := g.doJSON(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return plugins.PullRequest{}, err
	}
	pr := raw.toDomain(repo)
	ref := pr.HeadSHA
	if ref == "" {
		ref = pr.HeadBranch
	}
	if pr.CIState == "" && ref != "" {
		if ci, ciErr := g.GetCIStatus(ctx, repo, ref); ciErr == nil && ci.Overall != "" {
			pr.CIState = ci.Overall
		}
	}
	return pr, nil
}

func (g *GitLabProvider) ListReviewComments(ctx context.Context, repo string, number int) ([]plugins.ReviewComment, error) {
	projectPath, err := encodeGitLabProject(repo)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("merge request iid must be positive")
	}
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions?per_page=100", projectPath, number)
	var discussions []gitlabDiscussion
	if err := g.doJSON(ctx, http.MethodGet, path, nil, &discussions); err != nil {
		return nil, err
	}
	var out []plugins.ReviewComment
	for _, disc := range discussions {
		for _, note := range disc.Notes {
			if note.System {
				continue
			}
			var filePath string
			var line int
			if note.Position != nil {
				filePath = note.Position.NewPath
				if filePath == "" {
					filePath = note.Position.OldPath
				}
				line = note.Position.NewLine
				if line == 0 {
					line = note.Position.OldLine
				}
			}
			out = append(out, plugins.ReviewComment{
				ID:           "note:" + strconv.FormatInt(note.ID, 10),
				DiscussionID: "disc:" + disc.ID,
				Author:       note.Author.Username,
				Path:         filePath,
				Line:         line,
				Body:         note.Body,
				Resolved:     note.Resolved,
				CreatedAt:    note.CreatedAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (g *GitLabProvider) ReplyReviewComment(ctx context.Context, repo string, number int, commentID string, body string) (plugins.ReviewComment, error) {
	projectPath, err := encodeGitLabProject(repo)
	if err != nil {
		return plugins.ReviewComment{}, err
	}
	if number <= 0 {
		return plugins.ReviewComment{}, errors.New("merge request iid must be positive")
	}
	cleanBody := strings.TrimSpace(body)
	if cleanBody == "" {
		return plugins.ReviewComment{}, errors.New("comment body is required")
	}

	cid := strings.TrimSpace(commentID)
	var apiPath string
	discID := ""
	if strings.HasPrefix(cid, "disc:") {
		discID = strings.TrimPrefix(cid, "disc:")
		apiPath = fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s/notes",
			projectPath, number, url.PathEscape(discID))
	} else {
		apiPath = fmt.Sprintf("/projects/%s/merge_requests/%d/notes", projectPath, number)
	}
	var created gitlabNote
	if err := g.doJSON(ctx, http.MethodPost, apiPath, map[string]any{"body": cleanBody}, &created); err != nil {
		return plugins.ReviewComment{}, err
	}
	out := plugins.ReviewComment{
		ID:        "note:" + strconv.FormatInt(created.ID, 10),
		Author:    created.Author.Username,
		Body:      created.Body,
		CreatedAt: created.CreatedAt,
	}
	if discID != "" {
		out.DiscussionID = "disc:" + discID
	}
	return out, nil
}

func (g *GitLabProvider) GetCIStatus(ctx context.Context, repo string, ref string) (plugins.CIStatus, error) {
	projectPath, err := encodeGitLabProject(repo)
	if err != nil {
		return plugins.CIStatus{}, err
	}
	cleanRef := strings.TrimSpace(ref)
	if cleanRef == "" {
		return plugins.CIStatus{}, errors.New("ref is required for CI status")
	}

	q := url.Values{}
	if isGitSHA(cleanRef) {
		q.Set("sha", cleanRef)
	} else {
		q.Set("ref", cleanRef)
	}
	q.Set("per_page", "1")

	var pipelines []gitlabPipeline
	pipePath := fmt.Sprintf("/projects/%s/pipelines?%s", projectPath, q.Encode())
	if err := g.doJSON(ctx, http.MethodGet, pipePath, nil, &pipelines); err != nil {
		return plugins.CIStatus{}, err
	}
	if len(pipelines) == 0 {
		return plugins.CIStatus{
			Repo:    repo,
			Ref:     cleanRef,
			Overall: "unknown",
		}, nil
	}

	latest := pipelines[0]
	const maxJobPages = 5
	const perPage = 100
	var jobs []gitlabJob
	partial := false
	var warning string

	for page := 1; page <= maxJobPages; page++ {
		jobsPath := fmt.Sprintf("/projects/%s/pipelines/%d/jobs?per_page=%d&page=%d", projectPath, latest.ID, perPage, page)
		rawPage, hdr, jerr := g.doRawWithHeaders(ctx, http.MethodGet, jobsPath, nil)
		if jerr != nil {
			partial = true
			warning = "pipeline jobs incomplete: " + jerr.Error()
			break
		}
		var pageJobs []gitlabJob
		if uerr := json.Unmarshal(rawPage, &pageJobs); uerr != nil {
			partial = true
			warning = "decode pipeline jobs: " + uerr.Error()
			break
		}
		jobs = append(jobs, pageJobs...)
		nextPage := strings.TrimSpace(hdr.Get("X-Next-Page"))
		if nextPage == "" && len(pageJobs) < perPage {
			break
		}
		if nextPage == "" {
			break
		}
		if page == maxJobPages {
			partial = true
			warning = fmt.Sprintf("pipeline jobs truncated at %d entries", len(jobs))
		}
	}

	checks := make([]plugins.CICheck, 0, len(jobs))
	failedLogsFetched := 0
	for _, job := range jobs {
		status, conclusion := mapGitLabJobState(job.Status)
		chk := plugins.CICheck{
			Name:       job.Name,
			Status:     status,
			Conclusion: conclusion,
			DetailsURL: job.WebURL,
		}
		if isFailedConclusion(conclusion) && job.ID > 0 && failedLogsFetched < 3 {
			tracePath := fmt.Sprintf("/projects/%s/jobs/%d/trace", projectPath, job.ID)
			if rawTrace, terr := g.doRaw(ctx, http.MethodGet, tracePath, nil); terr == nil && len(rawTrace) > 0 {
				chk.LogExcerpt = g.redactTail(string(rawTrace))
				failedLogsFetched++
			}
		}
		checks = append(checks, chk)
	}

	// Preserve authoritative GitLab pipeline status (especially "failed") even
	// if job pages were truncated or failed to load.
	overall := aggregateCIState(checks, mapGitLabPipelineState(latest.Status), partial)
	return plugins.CIStatus{
		Repo:    repo,
		Ref:     cleanRef,
		Overall: overall,
		Partial: partial,
		Warning: warning,
		Checks:  checks,
	}, nil
}

func (g *GitLabProvider) CreatePullRequest(ctx context.Context, req plugins.CreatePullRequestRequest) (plugins.PullRequest, error) {
	projectPath, err := encodeGitLabProject(req.Repo)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.HeadBranch) == "" || strings.TrimSpace(req.BaseBranch) == "" {
		return plugins.PullRequest{}, errors.New("title, head_branch, and base_branch are required")
	}
	title := strings.TrimSpace(req.Title)
	if req.Draft && !strings.HasPrefix(strings.ToLower(title), "draft:") {
		title = "Draft: " + title
	}
	path := fmt.Sprintf("/projects/%s/merge_requests", projectPath)
	payload := map[string]any{
		"source_branch": strings.TrimSpace(req.HeadBranch),
		"target_branch": strings.TrimSpace(req.BaseBranch),
		"title":         title,
		"description":   req.Body,
	}
	var created gitlabMR
	if err := g.doJSON(ctx, http.MethodPost, path, payload, &created); err != nil {
		return plugins.PullRequest{}, err
	}
	return created.toDomain(req.Repo), nil
}

func (g *GitLabProvider) UpdatePullRequest(ctx context.Context, req plugins.UpdatePullRequestRequest) (plugins.PullRequest, error) {
	projectPath, err := encodeGitLabProject(req.Repo)
	if err != nil {
		return plugins.PullRequest{}, err
	}
	if req.Number <= 0 {
		return plugins.PullRequest{}, errors.New("merge request iid must be positive")
	}
	payload := map[string]any{}
	title := strings.TrimSpace(req.Title)
	if req.Draft != nil && title != "" {
		lower := strings.ToLower(title)
		if *req.Draft && !strings.HasPrefix(lower, "draft:") {
			title = "Draft: " + title
		} else if !*req.Draft && strings.HasPrefix(lower, "draft:") {
			title = strings.TrimSpace(title[len("draft:"):])
		}
	}
	if title != "" {
		payload["title"] = title
	}
	if req.Body != nil {
		payload["description"] = *req.Body
	}
	if strings.TrimSpace(req.BaseBranch) != "" {
		payload["target_branch"] = strings.TrimSpace(req.BaseBranch)
	}
	switch strings.ToLower(strings.TrimSpace(req.State)) {
	case "closed":
		payload["state_event"] = "close"
	case "open", "opened":
		payload["state_event"] = "reopen"
	}
	path := fmt.Sprintf("/projects/%s/merge_requests/%d", projectPath, req.Number)
	var updated gitlabMR
	if err := g.doJSON(ctx, http.MethodPut, path, payload, &updated); err != nil {
		return plugins.PullRequest{}, err
	}
	return updated.toDomain(req.Repo), nil
}

// MergePullRequest enforces Spec 020's hard human-only merge invariant BEFORE
// dispatching any HTTP request to GitLab.
func (g *GitLabProvider) MergePullRequest(ctx context.Context, req plugins.MergePullRequestRequest) (plugins.MergeResult, error) {
	if err := rules.DecideMergeAuthorization(req); err != nil {
		return plugins.MergeResult{}, err
	}
	projectPath, err := encodeGitLabProject(req.Repo)
	if err != nil {
		return plugins.MergeResult{}, err
	}
	method := strings.ToLower(strings.TrimSpace(req.Method))
	payload := map[string]any{}
	if method == "squash" {
		payload["squash"] = true
		if strings.TrimSpace(req.CommitTitle) != "" {
			payload["squash_commit_message"] = strings.TrimSpace(req.CommitTitle)
		}
	} else if strings.TrimSpace(req.CommitTitle) != "" {
		payload["merge_commit_message"] = strings.TrimSpace(req.CommitTitle)
	}
	if strings.TrimSpace(req.HeadSHA) != "" {
		payload["sha"] = strings.TrimSpace(req.HeadSHA)
	}

	path := fmt.Sprintf("/projects/%s/merge_requests/%d/merge", projectPath, req.Number)
	var merged gitlabMR
	if err := g.doJSON(ctx, http.MethodPut, path, payload, &merged); err != nil {
		return plugins.MergeResult{}, err
	}
	sha := merged.MergeCommitSHA
	if sha == "" {
		sha = merged.SquashCommitSHA
	}
	if sha == "" {
		sha = merged.SHA
	}
	return plugins.MergeResult{
		Merged:  strings.EqualFold(merged.State, "merged"),
		SHA:     sha,
		Message: "Merge request merged on GitLab",
	}, nil
}

func (g *GitLabProvider) token(ctx context.Context) (string, error) {
	if g.resolveToken == nil {
		return "", errors.New("gitlab credential resolver unavailable")
	}
	tok, err := g.resolveToken(ctx)
	if err != nil {
		return "", err
	}
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", errors.New("gitlab token not configured")
	}
	return tok, nil
}

func (g *GitLabProvider) doJSON(ctx context.Context, method, path string, body any, out any) error {
	raw, err := g.doRaw(ctx, method, path, body)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode gitlab response: %w", err)
	}
	return nil
}

func (g *GitLabProvider) doRaw(ctx context.Context, method, path string, body any) ([]byte, error) {
	raw, _, err := g.doRawWithHeaders(ctx, method, path, body)
	return raw, err
}

func (g *GitLabProvider) doRawWithHeaders(ctx context.Context, method, path string, body any) ([]byte, http.Header, error) {
	token, err := g.token(ctx)
	if err != nil {
		return nil, nil, err
	}
	var bodyReader io.Reader
	if body != nil {
		encoded, merr := json.Marshal(body)
		if merr != nil {
			return nil, nil, fmt.Errorf("encode gitlab request: %w", merr)
		}
		bodyReader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, bodyReader)
	if err != nil {
		return nil, nil, err
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(token)), "bearer ") {
		req.Header.Set("Authorization", strings.TrimSpace(token))
	} else {
		req.Header.Set("PRIVATE-TOKEN", token)
	}
	req.Header.Set("User-Agent", "conduit-githost/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, nil, errors.New(g.redactor.Redact(err.Error()).Text)
	}
	defer resp.Body.Close()

	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAPIResponseBytes))
	if rerr != nil {
		return nil, nil, fmt.Errorf("read gitlab response: %w", rerr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var glErr struct {
			Message any    `json:"message"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(raw, &glErr)
		msg := strings.TrimSpace(glErr.Error)
		if msg == "" && glErr.Message != nil {
			msg = fmt.Sprintf("%v", glErr.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		msg = redactShortMessage(g.redactor, msg, 400)
		return nil, nil, fmt.Errorf("gitlab api %s %s failed (%d): %s", method, path, resp.StatusCode, msg)
	}
	return raw, resp.Header, nil
}

func (g *GitLabProvider) redactTail(raw string) string {
	return redactThenTail(g.redactor, raw, g.maxLogExcerpt)
}

func encodeGitLabProject(repo string) (string, error) {
	cleaned := strings.Trim(strings.TrimSpace(repo), "/")
	if cleaned == "" || !strings.Contains(cleaned, "/") {
		return "", fmt.Errorf("invalid gitlab project path %q (expected group/project)", repo)
	}
	return url.PathEscape(cleaned), nil
}

func isGitSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

type gitlabUser struct {
	Username string `json:"username"`
}

type gitlabPipeline struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
}

type gitlabJob struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
}

type gitlabMR struct {
	ID                  int64           `json:"id"`
	IID                 int             `json:"iid"`
	Title               string          `json:"title"`
	Description         string          `json:"description"`
	State               string          `json:"state"`
	Draft               bool            `json:"draft"`
	WorkInProgress      bool            `json:"work_in_progress"`
	SourceBranch        string          `json:"source_branch"`
	TargetBranch        string          `json:"target_branch"`
	SHA                 string          `json:"sha"`
	MergeCommitSHA      string          `json:"merge_commit_sha"`
	SquashCommitSHA     string          `json:"squash_commit_sha"`
	WebURL              string          `json:"web_url"`
	HasConflicts        bool            `json:"has_conflicts"`
	MergeStatus         string          `json:"merge_status"`
	DetailedMergeStatus string          `json:"detailed_merge_status"`
	Author              gitlabUser      `json:"author"`
	HeadPipeline        *gitlabPipeline `json:"head_pipeline"`
	UpdatedAt           *time.Time      `json:"updated_at"`
}

func (m gitlabMR) toDomain(repo string) plugins.PullRequest {
	isDraft := m.Draft || m.WorkInProgress || strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.Title)), "draft:")
	state := strings.ToLower(strings.TrimSpace(m.State))
	switch state {
	case "opened":
		if isDraft {
			state = "draft"
		} else {
			state = "open"
		}
	case "merged":
		state = "merged"
	case "closed":
		state = "closed"
	}
	hasConflicts := m.HasConflicts || strings.EqualFold(m.DetailedMergeStatus, "conflict")
	mergeable := !hasConflicts && state == "open" && strings.EqualFold(m.MergeStatus, "can_be_merged")
	var mergeablePtr *bool
	if m.MergeStatus != "" || m.DetailedMergeStatus != "" || hasConflicts {
		mergeablePtr = &mergeable
	}
	ciState := ""
	if m.HeadPipeline != nil {
		ciState = mapGitLabPipelineState(m.HeadPipeline.Status)
	}
	return plugins.PullRequest{
		ID:           strconv.FormatInt(m.ID, 10),
		Number:       m.IID,
		Repo:         repo,
		Title:        m.Title,
		Body:         m.Description,
		State:        state,
		Draft:        isDraft,
		HeadBranch:   m.SourceBranch,
		HeadSHA:      m.SHA,
		BaseBranch:   m.TargetBranch,
		Author:       m.Author.Username,
		URL:          m.WebURL,
		Mergeable:    mergeablePtr,
		HasConflicts: hasConflicts,
		CIState:      ciState,
		UpdatedAt:    m.UpdatedAt,
	}
}

type gitlabNotePosition struct {
	NewPath string `json:"new_path"`
	OldPath string `json:"old_path"`
	NewLine int    `json:"new_line"`
	OldLine int    `json:"old_line"`
}

type gitlabNote struct {
	ID        int64               `json:"id"`
	Body      string              `json:"body"`
	Author    gitlabUser          `json:"author"`
	System    bool                `json:"system"`
	Resolved  bool                `json:"resolved"`
	Position  *gitlabNotePosition `json:"position"`
	CreatedAt time.Time           `json:"created_at"`
}

type gitlabDiscussion struct {
	ID    string       `json:"id"`
	Notes []gitlabNote `json:"notes"`
}

func mapGitLabPipelineState(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "success":
		return "passing"
	case "failed", "canceled":
		return "failing"
	case "running", "pending", "created", "waiting_for_resource", "preparing", "scheduled":
		return "pending"
	default:
		return "unknown"
	}
}

func mapGitLabJobState(s string) (status, conclusion string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "success":
		return "completed", "success"
	case "failed":
		return "completed", "failure"
	case "canceled", "cancelled":
		return "completed", "cancelled"
	case "skipped", "manual":
		return "completed", "neutral"
	case "running":
		return "in_progress", ""
	default:
		return "queued", ""
	}
}

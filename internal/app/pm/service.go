// Package pm implements the application-layer Official PM Provider & Unified
// Story Viewer service (CON-18 / Spec 020) strictly over consumer-side ports:
// listing providers + rate-limit budgets, listing stories, reading full story
// detail + comments + GitHub Spec Kit `tasks.md` progress, posting inline
// comments, transitioning story statuses, and executing approval-gated
// `@assistant` `conduit_pm_update` actions.
package pm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	EventStoryUpdated = "pm.story_updated"
)

var (
	ErrProviderNotFound  = errors.New("pm provider plugin not found or disabled")
	ErrInvalidRequest    = errors.New("invalid pm request")
	ErrUnsupportedAction = errors.New("pm action is not supported by provider")
)

// ProjectRootPort resolves a Conduit project ID to its canonical local repository path.
type ProjectRootPort interface {
	ResolveProjectRoot(ctx context.Context, projectID string) (string, error)
}

// PMRegistryPort lists registered plugins and resolves typed PMProvider instances.
type PMRegistryPort interface {
	List() []plugins.RuntimeSnapshot
	PMProvider(pluginID string) (plugins.PMProvider, error)
}

// Config injects all consumer-side ports into the PM application service.
type Config struct {
	Projects    ProjectRootPort
	Plugins     PMRegistryPort
	PublishLive func(kind string, payload any)
	Now         func() time.Time
}

// Service orchestrates Story Viewer queries, inline commenting, status transitions,
// Spec Kit task toggles, and approval-gated MCP PM updates.
type Service struct {
	projects    ProjectRootPort
	plugins     PMRegistryPort
	publishLive func(kind string, payload any)
	now         func() time.Time
}

// NewService constructs a PM application service.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		projects:    cfg.Projects,
		plugins:     cfg.Plugins,
		publishLive: cfg.PublishLive,
		now:         nowFn,
	}
}

// ProviderStatus summarizes one discovered PMProvider plugin and its rate-limit state.
type ProviderStatus struct {
	PluginID        string                     `json:"plugin_id"`
	Provider        string                     `json:"provider"`
	Name            string                     `json:"name"`
	Enabled         bool                       `json:"enabled"`
	Healthy         bool                       `json:"healthy"`
	SupportsComment bool                       `json:"supports_comment"`
	SupportsTasks   bool                       `json:"supports_tasks,omitempty"`
	RateLimit       *plugins.RateLimitSnapshot `json:"rate_limit,omitempty"`
	Error           string                     `json:"error,omitempty"`
}

// SpecTaskItem mirrors one parsed tasks.md checklist item for the Story Viewer UI.
type SpecTaskItem struct {
	Index   int    `json:"index"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Status  string `json:"status"` // pending | in_progress | done
	Section string `json:"section,omitempty"`
}

// SpecTaskSummary carries structured tasks.md progress for GitHub Spec Kit stories.
type SpecTaskSummary struct {
	Total      int            `json:"total"`
	Done       int            `json:"done"`
	InProgress int            `json:"in_progress"`
	Percent    int            `json:"percent"`
	Items      []SpecTaskItem `json:"items,omitempty"`
}

// StoryDetail is the unified Story Viewer read model combining story metadata,
// Markdown description, inline comments (with explicit error visibility),
// GitHub Spec Kit task progress, and provider rate-limit status.
type StoryDetail struct {
	Provider      string                     `json:"provider"`
	PluginID      string                     `json:"plugin_id"`
	ProjectID     string                     `json:"project_id,omitempty"`
	Story         plugins.Story              `json:"story"`
	Comments      []plugins.StoryComment     `json:"comments"`
	CommentsError string                     `json:"comments_error,omitempty"`
	SpecTasks     *SpecTaskSummary           `json:"spec_tasks,omitempty"`
	RateLimit     *plugins.RateLimitSnapshot `json:"rate_limit,omitempty"`
}

// ListStoriesQuery filters stories returned by ListStories.
type ListStoriesQuery struct {
	ProjectID  string
	Provider   string
	Team       string
	ProjectKey string
	Status     string
	Query      string
	Limit      int
}

// ListStoriesResult bundles normalized stories alongside provider health metadata.
type ListStoriesResult struct {
	Provider  string                     `json:"provider"`
	Stories   []plugins.Story            `json:"stories"`
	RateLimit *plugins.RateLimitSnapshot `json:"rate_limit,omitempty"`
}

// GetStoryQuery identifies a single story for Story Viewer inspection.
type GetStoryQuery struct {
	ProjectID string
	Provider  string
	StoryID   string
}

// AddCommentRequest posts an inline comment onto a PM story.
type AddCommentRequest struct {
	ProjectID string
	Provider  string
	StoryID   string
	Body      string
}

// TransitionStoryRequest moves a PM story to another workflow status.
type TransitionStoryRequest struct {
	ProjectID string
	Provider  string
	StoryID   string
	Status    string
}

// ToggleSpecTaskRequest toggles a checkbox item in a GitHub Spec Kit tasks.md.
type ToggleSpecTaskRequest struct {
	ProjectID string
	StoryID   string
	TaskIndex int
	Done      bool
}

// ListProviders returns all discovered PMProvider plugins with live health and
// rate-limit telemetry.
func (s *Service) ListProviders(ctx context.Context) ([]ProviderStatus, error) {
	if s.plugins == nil {
		return nil, errors.New("plugin registry is not configured")
	}
	snaps := s.plugins.List()
	out := make([]ProviderStatus, 0, len(snaps))
	for _, snap := range snaps {
		if snap.Manifest.Backend == nil || !slices.Contains(snap.Manifest.Backend.Capabilities, plugins.CapabilityPM) {
			continue
		}
		provName := canonicalProviderName(snap)
		st := ProviderStatus{
			PluginID:        snap.Manifest.ID,
			Provider:        provName,
			Name:            snap.Manifest.Name,
			Enabled:         snap.Enabled,
			SupportsComment: true,
			SupportsTasks:   provName == "speckit",
		}
		if !snap.Enabled {
			out = append(out, st)
			continue
		}
		pm, err := s.plugins.PMProvider(snap.Manifest.ID)
		if err != nil {
			st.Error = err.Error()
			out = append(out, st)
			continue
		}
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		info, infoErr := pm.ProviderInfo(pCtx)
		cancel()
		if infoErr != nil {
			st.Error = infoErr.Error()
		} else {
			st.Healthy = info.Healthy
		}
		if rl, ok := pm.(plugins.RateLimitInspector); ok {
			snapRL := rl.RateLimitStatus()
			st.RateLimit = &snapRL
		}
		out = append(out, st)
	}
	return out, nil
}

// ListStories queries stories from a named PM provider (linear, speckit, jira, clickup, or plugin ID).
func (s *Service) ListStories(ctx context.Context, q ListStoriesQuery) (ListStoriesResult, error) {
	provName, _, pm, err := s.resolveProvider(q.Provider)
	if err != nil {
		return ListStoriesResult{}, err
	}
	filter := plugins.StoryFilter{
		ProjectKey: strings.TrimSpace(q.ProjectKey),
		Team:       strings.TrimSpace(q.Team),
		Status:     strings.TrimSpace(q.Status),
		Query:      strings.TrimSpace(q.Query),
		Limit:      q.Limit,
	}
	if provName == "speckit" && filter.ProjectKey == "" {
		root, rerr := s.resolveProjectRoot(ctx, q.ProjectID)
		if rerr != nil {
			return ListStoriesResult{}, rerr
		}
		filter.ProjectKey = root
	}
	stories, err := pm.ListStories(ctx, filter)
	if err != nil {
		return ListStoriesResult{}, err
	}
	if stories == nil {
		stories = []plugins.Story{}
	}
	res := ListStoriesResult{
		Provider: provName,
		Stories:  stories,
	}
	if rl, ok := pm.(plugins.RateLimitInspector); ok {
		snap := rl.RateLimitStatus()
		res.RateLimit = &snap
	}
	return res, nil
}

// GetStoryDetail fetches a story and its inline comments for the unified Story Viewer.
// If comments fail to load, CommentsError is populated instead of pretending zero comments exist.
func (s *Service) GetStoryDetail(ctx context.Context, q GetStoryQuery) (StoryDetail, error) {
	storyID := strings.TrimSpace(q.StoryID)
	if storyID == "" {
		return StoryDetail{}, fmt.Errorf("%w: story_id is required", ErrInvalidRequest)
	}
	provName, pluginID, pm, err := s.resolveProvider(q.Provider)
	if err != nil {
		return StoryDetail{}, err
	}
	effectiveID, err := s.qualifyStoryID(ctx, provName, q.ProjectID, storyID)
	if err != nil {
		return StoryDetail{}, err
	}

	story, err := pm.GetStory(ctx, effectiveID)
	if err != nil {
		return StoryDetail{}, err
	}
	comments, cmtErr := pm.ListComments(ctx, effectiveID)
	if comments == nil {
		comments = []plugins.StoryComment{}
	}

	detail := StoryDetail{
		Provider:  provName,
		PluginID:  pluginID,
		ProjectID: strings.TrimSpace(q.ProjectID),
		Story:     story,
		Comments:  comments,
		SpecTasks: extractSpecTasks(story.Metadata),
	}
	if cmtErr != nil {
		detail.CommentsError = cmtErr.Error()
	}
	if rl, ok := pm.(plugins.RateLimitInspector); ok {
		snap := rl.RateLimitStatus()
		detail.RateLimit = &snap
	}
	return detail, nil
}

// AddComment posts an inline comment on a story through its PMProvider.
func (s *Service) AddComment(ctx context.Context, req AddCommentRequest) (plugins.StoryComment, error) {
	storyID := strings.TrimSpace(req.StoryID)
	body := strings.TrimSpace(req.Body)
	if storyID == "" || body == "" {
		return plugins.StoryComment{}, fmt.Errorf("%w: story_id and body are required", ErrInvalidRequest)
	}
	provName, _, pm, err := s.resolveProvider(req.Provider)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	effectiveID, err := s.qualifyStoryID(ctx, provName, req.ProjectID, storyID)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	cmt, err := pm.AddComment(ctx, effectiveID, body)
	if err != nil {
		return plugins.StoryComment{}, err
	}
	s.emit(EventStoryUpdated, map[string]any{
		"provider":   provName,
		"project_id": strings.TrimSpace(req.ProjectID),
		"story_id":   storyID,
		"action":     "comment",
	})
	return cmt, nil
}

// TransitionStory transitions a story to another workflow status through its PMProvider.
func (s *Service) TransitionStory(ctx context.Context, req TransitionStoryRequest) (plugins.Story, error) {
	storyID := strings.TrimSpace(req.StoryID)
	status := strings.TrimSpace(req.Status)
	if storyID == "" || status == "" {
		return plugins.Story{}, fmt.Errorf("%w: story_id and status are required", ErrInvalidRequest)
	}
	provName, _, pm, err := s.resolveProvider(req.Provider)
	if err != nil {
		return plugins.Story{}, err
	}
	effectiveID, err := s.qualifyStoryID(ctx, provName, req.ProjectID, storyID)
	if err != nil {
		return plugins.Story{}, err
	}
	updated, err := pm.TransitionStory(ctx, effectiveID, status)
	if err != nil {
		return plugins.Story{}, err
	}
	s.emit(EventStoryUpdated, map[string]any{
		"provider":   provName,
		"project_id": strings.TrimSpace(req.ProjectID),
		"story_id":   storyID,
		"status":     updated.Status,
		"action":     "transition",
	})
	return updated, nil
}

// ToggleSpecTask updates a checkbox item inside a GitHub Spec Kit `tasks.md`
// and emits a live update event so both the Story Viewer and Kanban board sync.
func (s *Service) ToggleSpecTask(ctx context.Context, req ToggleSpecTaskRequest) (StoryDetail, error) {
	storyID := strings.TrimSpace(req.StoryID)
	if storyID == "" || req.TaskIndex < 0 {
		return StoryDetail{}, fmt.Errorf("%w: story_id and non-negative task_index are required", ErrInvalidRequest)
	}
	provName, pluginID, pm, err := s.resolveProvider("speckit")
	if err != nil {
		return StoryDetail{}, err
	}
	toggler, ok := pm.(plugins.SpecTaskToggler)
	if !ok {
		return StoryDetail{}, fmt.Errorf("%w: provider does not support task toggling", ErrUnsupportedAction)
	}
	effectiveID, err := s.qualifyStoryID(ctx, provName, req.ProjectID, storyID)
	if err != nil {
		return StoryDetail{}, err
	}
	updated, err := toggler.ToggleTask(ctx, effectiveID, req.TaskIndex, req.Done)
	if err != nil {
		return StoryDetail{}, err
	}
	comments, cmtErr := pm.ListComments(ctx, effectiveID)
	if comments == nil {
		comments = []plugins.StoryComment{}
	}
	detail := StoryDetail{
		Provider:  provName,
		PluginID:  pluginID,
		ProjectID: strings.TrimSpace(req.ProjectID),
		Story:     updated,
		Comments:  comments,
		SpecTasks: extractSpecTasks(updated.Metadata),
	}
	if cmtErr != nil {
		detail.CommentsError = cmtErr.Error()
	}
	s.emit(EventStoryUpdated, map[string]any{
		"provider":   provName,
		"project_id": strings.TrimSpace(req.ProjectID),
		"story_id":   storyID,
		"action":     "toggle_task",
	})
	return detail, nil
}

// PMUpdateApprovalExecutor returns the domainapprovals.ActionExecutor bound to
// `conduit_pm_update`. It executes strictly against the approved provider,
// issue_id, and action recorded inside card.CanonicalArgsJSON.
func (s *Service) PMUpdateApprovalExecutor() domainapprovals.ActionExecutor {
	return pmUpdateApprovalExecutor{svc: s}
}

type pmUpdateApprovalExecutor struct {
	svc *Service
}

func (e pmUpdateApprovalExecutor) ExecuteApprovedAction(ctx context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
	var args struct {
		Provider string `json:"provider"`
		IssueID  string `json:"issue_id"`
		Action   string `json:"action"`
		Status   string `json:"status,omitempty"`
		Comment  string `json:"comment,omitempty"`
	}
	if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &args); err != nil {
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: invalid approved pm_update payload: %v", ErrInvalidRequest, err)
	}
	provider := strings.ToLower(strings.TrimSpace(args.Provider))
	issueID := strings.TrimSpace(args.IssueID)
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if provider == "" || issueID == "" || action == "" {
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: provider, issue_id, and action are required", ErrInvalidRequest)
	}

	resultPayload := map[string]any{
		"provider": provider,
		"issue_id": issueID,
		"action":   action,
	}
	var summaryParts []string

	switch action {
	case "comment":
		if strings.TrimSpace(args.Comment) == "" {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: comment body is required for comment action", ErrInvalidRequest)
		}
		cmt, err := e.svc.AddComment(ctx, AddCommentRequest{
			ProjectID: card.ProjectID,
			Provider:  provider,
			StoryID:   issueID,
			Body:      args.Comment,
		})
		if err != nil {
			return domainapprovals.ActionExecutionResult{}, err
		}
		resultPayload["comment"] = cmt
		summaryParts = append(summaryParts, fmt.Sprintf("Commented on %s issue %s", provider, issueID))

	case "set_status":
		if strings.TrimSpace(args.Status) == "" {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: status is required for set_status action", ErrInvalidRequest)
		}
		story, err := e.svc.TransitionStory(ctx, TransitionStoryRequest{
			ProjectID: card.ProjectID,
			Provider:  provider,
			StoryID:   issueID,
			Status:    args.Status,
		})
		if err != nil {
			return domainapprovals.ActionExecutionResult{}, err
		}
		resultPayload["story"] = story
		summaryParts = append(summaryParts, fmt.Sprintf("Moved %s issue %s to %s", provider, issueID, story.Status))

	case "update":
		if strings.TrimSpace(args.Status) == "" && strings.TrimSpace(args.Comment) == "" {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: update action requires status and/or comment", ErrInvalidRequest)
		}
		if strings.TrimSpace(args.Status) != "" {
			story, err := e.svc.TransitionStory(ctx, TransitionStoryRequest{
				ProjectID: card.ProjectID,
				Provider:  provider,
				StoryID:   issueID,
				Status:    args.Status,
			})
			if err != nil {
				return domainapprovals.ActionExecutionResult{}, err
			}
			resultPayload["story"] = story
			summaryParts = append(summaryParts, fmt.Sprintf("status -> %s", story.Status))
		}
		if strings.TrimSpace(args.Comment) != "" {
			cmt, err := e.svc.AddComment(ctx, AddCommentRequest{
				ProjectID: card.ProjectID,
				Provider:  provider,
				StoryID:   issueID,
				Body:      args.Comment,
			})
			if err != nil {
				return domainapprovals.ActionExecutionResult{}, err
			}
			resultPayload["comment"] = cmt
			summaryParts = append(summaryParts, "comment added")
		}

	default:
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: unsupported pm_update action %q", ErrInvalidRequest, action)
	}

	rawOut, _ := json.Marshal(resultPayload)
	redactedOut := redaction.Policy{}.Redact(string(rawOut)).Text
	return domainapprovals.ActionExecutionResult{
		OutputJSON: redactedOut,
		Summary:    strings.Join(summaryParts, "; "),
	}, nil
}

func (s *Service) resolveProvider(rawProvider string) (string, string, plugins.PMProvider, error) {
	if s.plugins == nil {
		return "", "", nil, errors.New("plugin registry is not configured")
	}
	want := strings.ToLower(strings.TrimSpace(rawProvider))
	if want == "" {
		return "", "", nil, fmt.Errorf("%w: provider is required", ErrInvalidRequest)
	}
	for _, snap := range s.plugins.List() {
		if snap.Manifest.Backend == nil || !slices.Contains(snap.Manifest.Backend.Capabilities, plugins.CapabilityPM) {
			continue
		}
		provName := canonicalProviderName(snap)
		if provName == want || strings.EqualFold(snap.Manifest.ID, want) || strings.EqualFold(snap.Manifest.ID, "conduit."+want) {
			pm, err := s.plugins.PMProvider(snap.Manifest.ID)
			if err != nil {
				return "", "", nil, fmt.Errorf("%w: %v", ErrProviderNotFound, err)
			}
			return provName, snap.Manifest.ID, pm, nil
		}
	}
	return "", "", nil, fmt.Errorf("%w: %s", ErrProviderNotFound, want)
}

func (s *Service) resolveProjectRoot(ctx context.Context, projectID string) (string, error) {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return "", fmt.Errorf("%w: project_id is required for GitHub Spec Kit", ErrInvalidRequest)
	}
	if s.projects == nil {
		return "", errors.New("project root resolver is not configured")
	}
	root, err := s.projects.ResolveProjectRoot(ctx, pid)
	if err != nil {
		return "", fmt.Errorf("resolve project root for %s: %w", pid, err)
	}
	return root, nil
}

func (s *Service) qualifyStoryID(ctx context.Context, provider, projectID, storyID string) (string, error) {
	if provider != "speckit" || strings.Contains(storyID, "::") {
		return storyID, nil
	}
	root, err := s.resolveProjectRoot(ctx, projectID)
	if err != nil {
		return "", err
	}
	return root + "::" + storyID, nil
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func canonicalProviderName(snap plugins.RuntimeSnapshot) string {
	if snap.Manifest.Backend != nil && strings.TrimSpace(snap.Manifest.Backend.CredentialProvider) != "" {
		return strings.ToLower(strings.TrimSpace(snap.Manifest.Backend.CredentialProvider))
	}
	if strings.EqualFold(snap.Manifest.ID, "conduit.speckit") {
		return "speckit"
	}
	return strings.TrimPrefix(strings.ToLower(snap.Manifest.ID), "conduit.")
}

func extractSpecTasks(meta map[string]string) *SpecTaskSummary {
	if len(meta) == 0 {
		return nil
	}
	total, _ := strconv.Atoi(meta["tasks_total"])
	done, _ := strconv.Atoi(meta["tasks_done"])
	inProg, _ := strconv.Atoi(meta["tasks_in_progress"])
	pct, _ := strconv.Atoi(meta["tasks_percent"])
	var items []SpecTaskItem
	if raw := strings.TrimSpace(meta["tasks_json"]); raw != "" {
		_ = json.Unmarshal([]byte(raw), &items)
	}
	if total == 0 && len(items) == 0 {
		return nil
	}
	return &SpecTaskSummary{
		Total:      total,
		Done:       done,
		InProgress: inProg,
		Percent:    pct,
		Items:      items,
	}
}

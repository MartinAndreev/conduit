package plugins

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrHumanMergeRequired is returned whenever a bot or automation attempts to
// merge a pull/merge request. Spec 020 hard invariant: Merge is human-only.
var ErrHumanMergeRequired = errors.New("pull request merge requires explicit human actor")

// ErrPluginCrashed indicates a plugin child process exited unexpectedly.
var ErrPluginCrashed = errors.New("plugin process crashed")

// ErrPluginNotRunning indicates a plugin RPC was attempted while not running.
var ErrPluginNotRunning = errors.New("plugin process is not running")

// ErrCallNotSent is ErrPluginNotRunning when the process surely did not get the
// call, so that it is safe to make it again.
var ErrCallNotSent = fmt.Errorf("the call was not sent: %w", ErrPluginNotRunning)

// ActorType distinguishes human actions from bot or automation actions.
type ActorType string

const (
	ActorHuman      ActorType = "human"
	ActorBot        ActorType = "bot"
	ActorAutomation ActorType = "automation"
)

// ProviderInfo describes a connected PM or Git host provider instance.
type ProviderInfo struct {
	PluginID     string               `json:"plugin_id"`
	ProviderName string               `json:"provider_name"`
	Capabilities []ProviderCapability `json:"capabilities"`
	Version      string               `json:"version,omitempty"`
	Healthy      bool                 `json:"healthy"`
}

// StoryFilter filters stories queried from a PMProvider.
type StoryFilter struct {
	ProjectKey string `json:"project_key,omitempty"`
	Team       string `json:"team,omitempty"`
	Status     string `json:"status,omitempty"`
	Query      string `json:"query,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// Story is the normalized PM story/ticket model shared by Story Viewer & Kanban.
type Story struct {
	ID          string            `json:"id"`
	Key         string            `json:"key"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Status      string            `json:"status"`
	StatusKind  string            `json:"status_kind,omitempty"`
	Priority    int               `json:"priority,omitempty"`
	Assignee    string            `json:"assignee,omitempty"`
	Team        string            `json:"team,omitempty"`
	URL         string            `json:"url,omitempty"`
	Labels      []string          `json:"labels,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	UpdatedAt   *time.Time        `json:"updated_at,omitempty"`
}

// StoryComment is a normalized comment on a PM story.
type StoryComment struct {
	ID        string    `json:"id"`
	StoryID   string    `json:"story_id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	URL       string    `json:"url,omitempty"`
}

// PMProvider is the typed Layer-1 contract for Linear, Jira, ClickUp, and
// GitHub Spec Kit providers.
type PMProvider interface {
	ProviderInfo(ctx context.Context) (ProviderInfo, error)
	ListStories(ctx context.Context, filter StoryFilter) ([]Story, error)
	GetStory(ctx context.Context, storyID string) (Story, error)
	ListComments(ctx context.Context, storyID string) ([]StoryComment, error)
	AddComment(ctx context.Context, storyID string, body string) (StoryComment, error)
	TransitionStory(ctx context.Context, storyID string, status string) (Story, error)
}

// RateLimitSnapshot is a read-only summary of a provider's outbound API budget
// and active 429 cooldown state.
type RateLimitSnapshot struct {
	Provider      string     `json:"provider"`
	WindowLimit   int        `json:"window_limit,omitempty"`
	WindowUsed    int        `json:"window_used,omitempty"`
	DailyLimit    int        `json:"daily_limit,omitempty"`
	DailyUsed     int        `json:"daily_used,omitempty"`
	RemoteLeft    *int       `json:"remote_remaining,omitempty"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
}

// RateLimitInspector is an optional capability implemented by PMProvider
// adapters that expose live rate-limit budget and cooldown status.
type RateLimitInspector interface {
	RateLimitStatus() RateLimitSnapshot
}

// SpecTaskToggler is an optional capability implemented by file-based spec
// providers (GitHub Spec Kit) that support toggling tasks.md checklist items.
type SpecTaskToggler interface {
	ToggleTask(ctx context.Context, storyID string, taskIndex int, done bool) (Story, error)
}

// PullRequestFilter filters pull/merge requests from a GitHostProvider.
type PullRequestFilter struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch,omitempty"`
	State  string `json:"state,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// PullRequest is the normalized PR/MR model shared by the PR Panel & Kanban.
type PullRequest struct {
	ID             string     `json:"id"`
	Number         int        `json:"number"`
	Repo           string     `json:"repo"`
	Title          string     `json:"title"`
	Body           string     `json:"body,omitempty"`
	State          string     `json:"state"`
	Draft          bool       `json:"draft"`
	HeadBranch     string     `json:"head_branch"`
	HeadSHA        string     `json:"head_sha,omitempty"`
	BaseBranch     string     `json:"base_branch"`
	Author         string     `json:"author,omitempty"`
	URL            string     `json:"url,omitempty"`
	Mergeable      *bool      `json:"mergeable,omitempty"`
	HasConflicts   bool       `json:"has_conflicts"`
	CIState        string     `json:"ci_state,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

// ReviewComment is a normalized PR/MR review discussion comment.
type ReviewComment struct {
	ID           string    `json:"id"`
	DiscussionID string    `json:"discussion_id,omitempty"`
	Author       string    `json:"author"`
	Path         string    `json:"path,omitempty"`
	Line         int       `json:"line,omitempty"`
	Body         string    `json:"body"`
	Resolved     bool      `json:"resolved,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	URL          string    `json:"url,omitempty"`
}

// CICheck describes an individual CI pipeline job or check run.
type CICheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	DetailsURL string `json:"details_url,omitempty"`
	LogExcerpt string `json:"log_excerpt,omitempty"`
}

// CIStatus summarizes the aggregate CI state for a commit/branch ref.
type CIStatus struct {
	Repo    string    `json:"repo"`
	Ref     string    `json:"ref"`
	Overall string    `json:"overall"`
	Partial bool      `json:"partial,omitempty"`
	Warning string    `json:"warning,omitempty"`
	Checks  []CICheck `json:"checks,omitempty"`
}

// CreatePullRequestRequest creates a PR/MR from an active thread.
type CreatePullRequestRequest struct {
	Repo       string `json:"repo"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	HeadBranch string `json:"head_branch"`
	BaseBranch string `json:"base_branch"`
	Draft      bool   `json:"draft"`
}

// UpdatePullRequestRequest updates metadata on an existing PR/MR.
// Body uses a pointer so an explicit empty string clears the remote description
// while nil leaves it untouched.
type UpdatePullRequestRequest struct {
	Repo       string  `json:"repo"`
	Number     int     `json:"number"`
	Title      string  `json:"title,omitempty"`
	Body       *string `json:"body,omitempty"`
	BaseBranch string  `json:"base_branch,omitempty"`
	State      string  `json:"state,omitempty"`
	Draft      *bool   `json:"draft,omitempty"`
}

// PullRequestUpdater is an optional capability interface implemented by
// GitHostProvider adapters that support updating an existing PR/MR in place.
type PullRequestUpdater interface {
	UpdatePullRequest(ctx context.Context, req UpdatePullRequestRequest) (PullRequest, error)
}

// MergePullRequestRequest carries explicit actor attribution so the daemon
// can enforce Spec 020's human-only Merge invariant before touching the remote host.
type MergePullRequestRequest struct {
	Repo        string    `json:"repo"`
	Number      int       `json:"number"`
	HeadSHA     string    `json:"head_sha,omitempty"`
	Method      string    `json:"method,omitempty"` // merge | squash | rebase
	Actor       ActorType `json:"actor"`
	ActorID     string    `json:"actor_id,omitempty"`
	CommitTitle string    `json:"commit_title,omitempty"`
}

// MergeResult reports the outcome of a human-initiated merge.
type MergeResult struct {
	Merged  bool   `json:"merged"`
	SHA     string `json:"sha,omitempty"`
	Message string `json:"message,omitempty"`
}

// GitHostProvider is the typed Layer-1 contract for GitHub and GitLab providers.
type GitHostProvider interface {
	ProviderInfo(ctx context.Context) (ProviderInfo, error)
	ListPullRequests(ctx context.Context, filter PullRequestFilter) ([]PullRequest, error)
	GetPullRequest(ctx context.Context, repo string, number int) (PullRequest, error)
	ListReviewComments(ctx context.Context, repo string, number int) ([]ReviewComment, error)
	ReplyReviewComment(ctx context.Context, repo string, number int, commentID string, body string) (ReviewComment, error)
	GetCIStatus(ctx context.Context, repo string, ref string) (CIStatus, error)
	CreatePullRequest(ctx context.Context, req CreatePullRequestRequest) (PullRequest, error)
	MergePullRequest(ctx context.Context, req MergePullRequestRequest) (MergeResult, error)
}

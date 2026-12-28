package pluginsinfra

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// RPCProvider adapts an isolated ProcessHost to the typed PMProvider and
// GitHostProvider contracts defined in `internal/plugins`.
type RPCProvider struct {
	host *ProcessHost
}

var (
	_ plugins.PMProvider      = (*RPCProvider)(nil)
	_ plugins.GitHostProvider = (*RPCProvider)(nil)
)

// NewRPCProvider wraps host with typed PMProvider and GitHostProvider RPC methods.
func NewRPCProvider(host *ProcessHost) *RPCProvider {
	return &RPCProvider{host: host}
}

func (p *RPCProvider) ProviderInfo(ctx context.Context) (plugins.ProviderInfo, error) {
	var out plugins.ProviderInfo
	err := p.host.Call(ctx, "provider.info", map[string]any{}, &out)
	return out, err
}

func (p *RPCProvider) ListStories(ctx context.Context, filter plugins.StoryFilter) ([]plugins.Story, error) {
	var out struct {
		Stories []plugins.Story `json:"stories"`
	}
	err := p.host.Call(ctx, "pm.list_stories", filter, &out)
	return out.Stories, err
}

func (p *RPCProvider) GetStory(ctx context.Context, storyID string) (plugins.Story, error) {
	var out plugins.Story
	err := p.host.Call(ctx, "pm.get_story", map[string]any{"story_id": storyID}, &out)
	return out, err
}

func (p *RPCProvider) ListComments(ctx context.Context, storyID string) ([]plugins.StoryComment, error) {
	var out struct {
		Comments []plugins.StoryComment `json:"comments"`
	}
	err := p.host.Call(ctx, "pm.list_comments", map[string]any{"story_id": storyID}, &out)
	return out.Comments, err
}

func (p *RPCProvider) AddComment(ctx context.Context, storyID string, body string) (plugins.StoryComment, error) {
	var out plugins.StoryComment
	err := p.host.Call(ctx, "pm.add_comment", map[string]any{"story_id": storyID, "body": body}, &out)
	return out, err
}

func (p *RPCProvider) TransitionStory(ctx context.Context, storyID string, status string) (plugins.Story, error) {
	var out plugins.Story
	err := p.host.Call(ctx, "pm.transition_story", map[string]any{"story_id": storyID, "status": status}, &out)
	return out, err
}

func (p *RPCProvider) ListPullRequests(ctx context.Context, filter plugins.PullRequestFilter) ([]plugins.PullRequest, error) {
	var out struct {
		PullRequests []plugins.PullRequest `json:"pull_requests"`
	}
	err := p.host.Call(ctx, "git.list_prs", filter, &out)
	return out.PullRequests, err
}

func (p *RPCProvider) GetPullRequest(ctx context.Context, repo string, number int) (plugins.PullRequest, error) {
	var out plugins.PullRequest
	err := p.host.Call(ctx, "git.get_pr", map[string]any{"repo": repo, "number": number}, &out)
	return out, err
}

func (p *RPCProvider) ListReviewComments(ctx context.Context, repo string, number int) ([]plugins.ReviewComment, error) {
	var out struct {
		Comments []plugins.ReviewComment `json:"comments"`
	}
	err := p.host.Call(ctx, "git.list_review_comments", map[string]any{"repo": repo, "number": number}, &out)
	return out.Comments, err
}

func (p *RPCProvider) ReplyReviewComment(ctx context.Context, repo string, number int, commentID string, body string) (plugins.ReviewComment, error) {
	var out plugins.ReviewComment
	err := p.host.Call(ctx, "git.reply_review_comment", map[string]any{
		"repo":       repo,
		"number":     number,
		"comment_id": commentID,
		"body":       body,
	}, &out)
	return out, err
}

func (p *RPCProvider) GetCIStatus(ctx context.Context, repo string, ref string) (plugins.CIStatus, error) {
	var out plugins.CIStatus
	err := p.host.Call(ctx, "git.ci_status", map[string]any{"repo": repo, "ref": ref}, &out)
	return out, err
}

func (p *RPCProvider) CreatePullRequest(ctx context.Context, req plugins.CreatePullRequestRequest) (plugins.PullRequest, error) {
	var out plugins.PullRequest
	err := p.host.Call(ctx, "git.create_pr", req, &out)
	return out, err
}

// MergePullRequest enforces Spec 020's hard human-only Merge invariant BEFORE
// dispatching any RPC to the isolated plugin process.
func (p *RPCProvider) MergePullRequest(ctx context.Context, req plugins.MergePullRequestRequest) (plugins.MergeResult, error) {
	if err := rules.DecideMergeAuthorization(req); err != nil {
		return plugins.MergeResult{}, err
	}
	var out plugins.MergeResult
	err := p.host.Call(ctx, "git.merge_pr", req, &out)
	return out, err
}

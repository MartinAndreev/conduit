// Package pullrequests implements the application-layer GitHub & GitLab PR/MR
// monitoring and action service (CON-17 / Spec 020) strictly over consumer-side
// ports: per-thread PR/MR status, review comments, CI pipeline checks + redacted
// log excerpts, conflict detection, PR create/update, comment replies, and
// target-bound human-only Merge enforcement.
package pullrequests

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/plugins"
	pluginrules "github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

const (
	EventPRUpdated        = "pr.updated"
	EventCIFailed         = "pr.ci_failed"
	defaultMergeIntentTTL = 60 * time.Second
)

var (
	ErrRemoteNotDetected = errors.New("no supported GitHub or GitLab remote detected for project")
	ErrProviderNotReady  = errors.New("git host provider unavailable")
	ErrInvalidRequest    = errors.New("invalid pull request command")
	ErrTargetMismatch    = errors.New("approved target does not match project repository")
	ErrMergeConflict     = errors.New("pull request has merge conflicts or is not mergeable")
)

// DetectedRemote identifies the resolved Git hosting provider and repository.
// It never exposes raw remote URLs so embedded URL credentials cannot leak.
type DetectedRemote struct {
	PluginID     string `json:"plugin_id"`     // conduit.github | conduit.gitlab
	ProviderName string `json:"provider_name"` // github | gitlab
	Host         string `json:"host"`
	Repo         string `json:"repo"`
}

// ProjectRootPort resolves a registered project ID to its canonical local path.
type ProjectRootPort interface {
	ResolveProjectRoot(ctx context.Context, projectID string) (string, error)
}

// RemoteDetectorPort inspects a local repository/worktree for Git remote and branch metadata.
type RemoteDetectorPort interface {
	DetectRemote(ctx context.Context, repoRoot string) (DetectedRemote, error)
	CurrentBranch(ctx context.Context, repoRoot string) (string, error)
	DefaultBaseBranch(ctx context.Context, repoRoot string) string
}

// BranchPusher is optionally implemented by RemoteDetectorPort adapters to
// push the local head branch to the remote before creating a pull/merge request.
type BranchPusher interface {
	PushBranch(ctx context.Context, repoRoot, branch string) error
}

// GitHostRegistryPort resolves a typed GitHostProvider by plugin ID.
type GitHostRegistryPort interface {
	GitHostProvider(pluginID string) (plugins.GitHostProvider, error)
}

// PRCachePort reads and upserts worktree & PR cache rows.
type PRCachePort interface {
	ListWorktrees(ctx context.Context, projectID, threadID string) ([]projectstate.WorktreeCache, error)
	ListPullRequests(ctx context.Context, filter projectstate.PRFilter) ([]projectstate.PullRequestCache, error)
	UpsertPullRequest(ctx context.Context, pr projectstate.PullRequestCache, expectedVersion int64) (projectstate.PullRequestCache, error)
}

// Config injects all consumer-side ports into the Pull Requests service.
type Config struct {
	Projects       ProjectRootPort
	Remotes        RemoteDetectorPort
	Plugins        GitHostRegistryPort
	Cache          PRCachePort
	DraftGenerator DraftGeneratorPort
	PublishLive    func(kind string, payload any)
	Now            func() time.Time
	MergeIntentTTL time.Duration
}

type storedMergeIntent struct {
	ProjectID string
	Provider  string
	Repo      string
	Number    int
	HeadSHA   string
	Method    string
	ExpiresAt time.Time
}

// Service coordinates PR/MR monitoring, actions, Turso cache sync, and human-only merge.
type Service struct {
	projects       ProjectRootPort
	remotes        RemoteDetectorPort
	plugins        GitHostRegistryPort
	cache          PRCachePort
	draftGenerator DraftGeneratorPort
	publishLive    func(kind string, payload any)
	now            func() time.Time
	mergeIntentTTL time.Duration

	mu           sync.Mutex
	mergeIntents map[string]storedMergeIntent
	lastCIState  map[string]string
}

// NewService creates a Pull Requests application service.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	ttl := cfg.MergeIntentTTL
	if ttl <= 0 {
		ttl = defaultMergeIntentTTL
	}
	return &Service{
		projects:       cfg.Projects,
		remotes:        cfg.Remotes,
		plugins:        cfg.Plugins,
		cache:          cfg.Cache,
		draftGenerator: cfg.DraftGenerator,
		publishLive:    cfg.PublishLive,
		now:            nowFn,
		mergeIntentTTL: ttl,
		mergeIntents:   make(map[string]storedMergeIntent),
		lastCIState:    make(map[string]string),
	}
}

// MonitorQuery requests per-thread PR/MR state, CI checks, and review comments.
type MonitorQuery struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
	Branch     string
	State      string // open | all | closed
}

// PullRequestDetail bundles live PR metadata, CI checks/logs, and review comments.
type PullRequestDetail struct {
	PR             plugins.PullRequest     `json:"pr"`
	CI             plugins.CIStatus        `json:"ci"`
	Comments       []plugins.ReviewComment `json:"comments"`
	CommentsError  string                  `json:"comments_error,omitempty"`
	Provider       string                  `json:"provider"` // github | gitlab
	UnresolvedCnt  int                     `json:"unresolved_review_count"`
	MatchesBranch  bool                    `json:"matches_branch"`
	CachedID       string                  `json:"cached_id,omitempty"`
	CacheWarning   string                  `json:"cache_warning,omitempty"`
}

// MonitorView is the complete response rendered by the Inspector PR Panel.
type MonitorView struct {
	ProjectID    string              `json:"project_id"`
	ThreadID     string              `json:"thread_id,omitempty"`
	WorktreeID   string              `json:"worktree_id,omitempty"`
	Remote       *DetectedRemote     `json:"remote,omitempty"`
	ActiveBranch string              `json:"active_branch,omitempty"`
	BaseBranch   string              `json:"base_branch,omitempty"`
	AuthRequired bool                `json:"auth_required"`
	Warning      string              `json:"warning,omitempty"`
	PullRequests []PullRequestDetail `json:"pull_requests"`
	SyncedAt     time.Time           `json:"synced_at"`
}

// CreateOrUpdatePRRequest creates a new PR/Draft PR or updates an existing one.
// Body uses a pointer so clearing a PR description sends an explicit empty string.
type CreateOrUpdatePRRequest struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
	Number     int // >0 updates an existing PR/MR
	Title      string
	Body       *string
	HeadBranch string
	BaseBranch string
	Draft      bool
}

// ReplyCommentRequest posts a reply to an inline review discussion or general PR thread.
type ReplyCommentRequest struct {
	ProjectID string
	ThreadID  string
	Number    int
	CommentID string
	Body      string
}

// MergeIntentRequest prepares a single-use, target-bound human merge challenge.
type MergeIntentRequest struct {
	ProjectID       string
	ThreadID        string
	WorktreeID      string
	Number          int
	Method          string
	ExpectedHeadSHA string
	Actor           plugins.ActorType
}

// HumanMergeIntent is the single-use challenge bound to a reviewed PR head SHA.
type HumanMergeIntent struct {
	MergeToken string    `json:"merge_token"`
	Provider   string    `json:"provider"`
	Repo       string    `json:"repo"`
	Number     int       `json:"number"`
	HeadSHA    string    `json:"head_sha"`
	Method     string    `json:"method"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// HumanMergeRequest enforces explicit target-bound human-only merge confirmation.
type HumanMergeRequest struct {
	ProjectID       string
	ThreadID        string
	WorktreeID      string
	Number          int
	Method          string // squash | merge | rebase
	CommitTitle     string
	ExpectedHeadSHA string
	MergeToken      string
	Actor           plugins.ActorType
	ActorID         string
	ConfirmHuman    bool
}

// AssociationDecision is the deterministic policy deciding whether a hydrated
// PR should be bound to the viewing thread/worktree in pull_request_cache.
type AssociationDecision struct {
	BindToViewingThread bool
	Reason              string
}

// DecideThreadAssociation ensures repository-wide fallback listings never steal
// or overwrite an existing thread/worktree association.
func DecideThreadAssociation(prHeadBranch, viewingBranch string, isRepoFallback, explicitMutation bool) AssociationDecision {
	if explicitMutation {
		return AssociationDecision{BindToViewingThread: true, Reason: "explicit thread mutation"}
	}
	if isRepoFallback {
		return AssociationDecision{BindToViewingThread: false, Reason: "repository fallback read does not own thread association"}
	}
	if strings.TrimSpace(viewingBranch) != "" && strings.TrimSpace(prHeadBranch) == strings.TrimSpace(viewingBranch) {
		return AssociationDecision{BindToViewingThread: true, Reason: "pull request head branch matches viewing thread"}
	}
	return AssociationDecision{BindToViewingThread: false, Reason: "pull request branch does not match viewing thread"}
}

// GetMonitorView resolves the project's GitHub/GitLab remote and active branch,
// fetches live PRs, CI status + failed job logs, and review comments, syncs them
// into the project PR cache, and returns a rich view without hard-failing when
// credentials or remotes are not yet configured.
func (s *Service) GetMonitorView(ctx context.Context, q MonitorQuery) (MonitorView, error) {
	projectID := strings.TrimSpace(q.ProjectID)
	if projectID == "" {
		return MonitorView{}, fmt.Errorf("%w: project_id is required", ErrInvalidRequest)
	}
	view := MonitorView{
		ProjectID:    projectID,
		ThreadID:     strings.TrimSpace(q.ThreadID),
		WorktreeID:   strings.TrimSpace(q.WorktreeID),
		PullRequests: []PullRequestDetail{},
		SyncedAt:     s.now(),
	}

	repoRoot, branch, baseBranch, wtID, err := s.resolveWorkspaceContext(ctx, projectID, view.ThreadID, view.WorktreeID, strings.TrimSpace(q.Branch))
	if err != nil {
		view.Warning = err.Error()
		return view, nil
	}
	view.WorktreeID = wtID
	view.ActiveBranch = branch
	view.BaseBranch = baseBranch

	remote, err := s.remotes.DetectRemote(ctx, repoRoot)
	if err != nil {
		view.Warning = err.Error()
		return view, nil
	}
	view.Remote = &remote

	provider, err := s.plugins.GitHostProvider(remote.PluginID)
	if err != nil {
		view.Warning = err.Error()
		return view, nil
	}

	filter := plugins.PullRequestFilter{
		Repo:  remote.Repo,
		State: strings.TrimSpace(q.State),
		Limit: 10,
	}
	if branch != "" && branch != baseBranch {
		filter.Branch = branch
	}

	prs, err := provider.ListPullRequests(ctx, filter)
	if err != nil {
		if isAuthError(err) {
			view.AuthRequired = true
		}
		view.Warning = err.Error()
		return view, nil
	}

	isFallback := false
	if len(prs) == 0 && filter.Branch != "" && (filter.State == "" || filter.State == "open") {
		allFilter := filter
		allFilter.State = "all"
		allFilter.Limit = 5
		if branchHistory, herr := provider.ListPullRequests(ctx, allFilter); herr == nil {
			prs = branchHistory
		}
	}

	if len(prs) == 0 && filter.Branch != "" {
		if repoOpen, rerr := provider.ListPullRequests(ctx, plugins.PullRequestFilter{
			Repo:  remote.Repo,
			State: "open",
			Limit: 5,
		}); rerr == nil {
			prs = repoOpen
			isFallback = true
		}
	}

	for _, summary := range prs {
		assoc := DecideThreadAssociation(summary.HeadBranch, branch, isFallback, false)
		detail := s.hydratePullRequest(ctx, provider, remote, summary, projectID, view.ThreadID, view.WorktreeID, assoc.BindToViewingThread)
		view.PullRequests = append(view.PullRequests, detail)
		if s.publishLive != nil && detail.CI.Overall != "" {
			ciKey := fmt.Sprintf("%s:%d", projectID, detail.PR.Number)
			transitionedToFailing := false
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				if s.lastCIState == nil {
					s.lastCIState = make(map[string]string)
				}
				prev := s.lastCIState[ciKey]
				s.lastCIState[ciKey] = detail.CI.Overall
				if detail.CI.Overall == "failing" && prev != "failing" {
					transitionedToFailing = true
				}
				return nil
			})
			if transitionedToFailing {
				failed := []string{}
				for _, chk := range detail.CI.Checks {
					if chk.Status == "failing" || chk.Status == "failed" || chk.Conclusion == "failure" {
						failed = append(failed, chk.Name)
					}
				}
				s.publishLive(EventCIFailed, CIFailure{
					ProjectID: projectID,
					ThreadID:  view.ThreadID,
					Branch:    detail.PR.HeadBranch,
					PRNumber:  detail.PR.Number,
					Checks:    failed,
					Summary:   strings.Join(failed, "; "),
				})
			}
		}
	}
	return view, nil
}

// GetPullRequestDetail fetches full details (state, conflicts, CI logs, comments)
// for a single PR/MR number.
func (s *Service) GetPullRequestDetail(ctx context.Context, projectID string, number int, threadID, worktreeID string) (PullRequestDetail, error) {
	if strings.TrimSpace(projectID) == "" || number <= 0 {
		return PullRequestDetail{}, fmt.Errorf("%w: project_id and positive PR number are required", ErrInvalidRequest)
	}
	repoRoot, branch, _, wtID, err := s.resolveWorkspaceContext(ctx, projectID, threadID, worktreeID, "")
	if err != nil {
		return PullRequestDetail{}, err
	}
	remote, err := s.remotes.DetectRemote(ctx, repoRoot)
	if err != nil {
		return PullRequestDetail{}, fmt.Errorf("%w: %v", ErrRemoteNotDetected, err)
	}
	provider, err := s.plugins.GitHostProvider(remote.PluginID)
	if err != nil {
		return PullRequestDetail{}, fmt.Errorf("%w: %v", ErrProviderNotReady, err)
	}
	pr, err := provider.GetPullRequest(ctx, remote.Repo, number)
	if err != nil {
		return PullRequestDetail{}, err
	}
	assoc := DecideThreadAssociation(pr.HeadBranch, branch, false, false)
	return s.hydratePullRequest(ctx, provider, remote, pr, projectID, threadID, wtID, assoc.BindToViewingThread), nil
}

// CreateOrUpdatePullRequest creates a new PR/Draft PR or updates an existing one.
func (s *Service) CreateOrUpdatePullRequest(ctx context.Context, req CreateOrUpdatePRRequest) (PullRequestDetail, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		return PullRequestDetail{}, fmt.Errorf("%w: project_id is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Title) == "" && req.Number <= 0 {
		return PullRequestDetail{}, fmt.Errorf("%w: title is required", ErrInvalidRequest)
	}
	repoRoot, detectedBranch, detectedBase, wtID, err := s.resolveWorkspaceContext(ctx, projectID, req.ThreadID, req.WorktreeID, req.HeadBranch)
	if err != nil {
		return PullRequestDetail{}, err
	}
	remote, err := s.remotes.DetectRemote(ctx, repoRoot)
	if err != nil {
		return PullRequestDetail{}, fmt.Errorf("%w: %v", ErrRemoteNotDetected, err)
	}
	provider, err := s.plugins.GitHostProvider(remote.PluginID)
	if err != nil {
		return PullRequestDetail{}, fmt.Errorf("%w: %v", ErrProviderNotReady, err)
	}

	head := strings.TrimSpace(req.HeadBranch)
	if head == "" {
		head = detectedBranch
	}
	base := strings.TrimSpace(req.BaseBranch)
	if base == "" {
		base = detectedBase
	}

	var pr plugins.PullRequest
	if req.Number > 0 {
		updater, ok := provider.(plugins.PullRequestUpdater)
		if !ok {
			return PullRequestDetail{}, fmt.Errorf("provider %s does not support updating pull requests", remote.ProviderName)
		}
		draft := req.Draft
		pr, err = updater.UpdatePullRequest(ctx, plugins.UpdatePullRequestRequest{
			Repo:       remote.Repo,
			Number:     req.Number,
			Title:      strings.TrimSpace(req.Title),
			Body:       req.Body,
			BaseBranch: base,
			Draft:      &draft,
		})
	} else {
		if head == "" || base == "" {
			return PullRequestDetail{}, fmt.Errorf("%w: head_branch and base_branch are required", ErrInvalidRequest)
		}
		if pusher, ok := s.remotes.(BranchPusher); ok {
			if err := pusher.PushBranch(ctx, repoRoot, head); err != nil {
				return PullRequestDetail{}, err
			}
		}
		bodyText := ""
		if req.Body != nil {
			bodyText = *req.Body
		}
		pr, err = provider.CreatePullRequest(ctx, plugins.CreatePullRequestRequest{
			Repo:       remote.Repo,
			Title:      strings.TrimSpace(req.Title),
			Body:       bodyText,
			HeadBranch: head,
			BaseBranch: base,
			Draft:      req.Draft,
		})
	}
	if err != nil {
		return PullRequestDetail{}, err
	}

	detail := s.hydratePullRequest(ctx, provider, remote, pr, projectID, req.ThreadID, wtID, true)
	s.emitUpdated(projectID, req.ThreadID, remote.ProviderName, pr.Number, pr.State)
	return detail, nil
}

// ReplyComment replies to a PR/MR review comment or posts a general comment.
func (s *Service) ReplyComment(ctx context.Context, req ReplyCommentRequest) (plugins.ReviewComment, error) {
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" || req.Number <= 0 || strings.TrimSpace(req.Body) == "" {
		return plugins.ReviewComment{}, fmt.Errorf("%w: project_id, PR number, and comment body are required", ErrInvalidRequest)
	}
	provider, remote, err := s.resolveProvider(ctx, projectID, req.ThreadID, "")
	if err != nil {
		return plugins.ReviewComment{}, err
	}
	comment, err := provider.ReplyReviewComment(ctx, remote.Repo, req.Number, strings.TrimSpace(req.CommentID), strings.TrimSpace(req.Body))
	if err != nil {
		return plugins.ReviewComment{}, err
	}
	s.emitUpdated(projectID, req.ThreadID, remote.ProviderName, req.Number, "commented")
	return comment, nil
}

// PrepareHumanMergeIntent inspects the live PR state and issues a short-lived,
// single-use merge token cryptographically bound to (project, provider, repo,
// PR number, head SHA, and merge method).
func (s *Service) PrepareHumanMergeIntent(ctx context.Context, req MergeIntentRequest) (HumanMergeIntent, error) {
	if req.Actor != plugins.ActorHuman {
		return HumanMergeIntent{}, fmt.Errorf("%w: merge intent requires human actor", plugins.ErrHumanMergeRequired)
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" || req.Number <= 0 {
		return HumanMergeIntent{}, fmt.Errorf("%w: project_id and positive PR number are required", ErrInvalidRequest)
	}
	method := normalizeMergeMethod(req.Method)
	if method == "" {
		return HumanMergeIntent{}, fmt.Errorf("%w: unsupported merge method %q", ErrInvalidRequest, req.Method)
	}
	provider, remote, err := s.resolveProvider(ctx, projectID, req.ThreadID, req.WorktreeID)
	if err != nil {
		return HumanMergeIntent{}, err
	}
	pr, err := provider.GetPullRequest(ctx, remote.Repo, req.Number)
	if err != nil {
		return HumanMergeIntent{}, err
	}
	if pr.Draft || pr.State == "draft" || pr.State == "merged" || pr.State == "closed" || pr.HasConflicts {
		return HumanMergeIntent{}, fmt.Errorf("%w: PR #%d state=%s draft=%v conflicts=%v", ErrMergeConflict, pr.Number, pr.State, pr.Draft, pr.HasConflicts)
	}
	if exp := strings.TrimSpace(req.ExpectedHeadSHA); exp != "" && pr.HeadSHA != "" && exp != pr.HeadSHA {
		return HumanMergeIntent{}, fmt.Errorf("%w: PR head SHA changed (expected %s, current %s)", ErrTargetMismatch, exp, pr.HeadSHA)
	}

	rawTok := make([]byte, 32)
	if _, err := rand.Read(rawTok); err != nil {
		return HumanMergeIntent{}, fmt.Errorf("generate merge intent token: %w", err)
	}
	token := hex.EncodeToString(rawTok)
	now := s.now()
	expiresAt := now.Add(s.mergeIntentTTL)

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for k, v := range s.mergeIntents {
			if now.After(v.ExpiresAt) {
				delete(s.mergeIntents, k)
			}
		}
		s.mergeIntents[token] = storedMergeIntent{
			ProjectID: projectID,
			Provider:  remote.ProviderName,
			Repo:      remote.Repo,
			Number:    req.Number,
			HeadSHA:   pr.HeadSHA,
			Method:    method,
			ExpiresAt: expiresAt,
		}
		return nil
	})

	return HumanMergeIntent{
		MergeToken: token,
		Provider:   remote.ProviderName,
		Repo:       remote.Repo,
		Number:     req.Number,
		HeadSHA:    pr.HeadSHA,
		Method:     method,
		ExpiresAt:  expiresAt,
	}, nil
}

// HumanMergePullRequest executes a merge strictly for an explicit human action
// backed by a server-issued, single-use, target-bound MergeToken.
func (s *Service) HumanMergePullRequest(ctx context.Context, req HumanMergeRequest) (plugins.MergeResult, error) {
	if !req.ConfirmHuman || req.Actor != plugins.ActorHuman {
		return plugins.MergeResult{}, fmt.Errorf("%w: explicit human confirmation required", plugins.ErrHumanMergeRequired)
	}
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" || req.Number <= 0 {
		return plugins.MergeResult{}, fmt.Errorf("%w: project_id and positive PR number are required", ErrInvalidRequest)
	}
	token := strings.TrimSpace(req.MergeToken)
	if token == "" {
		return plugins.MergeResult{}, fmt.Errorf("%w: single-use human merge_token is required", plugins.ErrHumanMergeRequired)
	}
	method := normalizeMergeMethod(req.Method)
	if method == "" {
		return plugins.MergeResult{}, fmt.Errorf("%w: unsupported merge method %q", ErrInvalidRequest, req.Method)
	}

	provider, remote, err := s.resolveProvider(ctx, projectID, req.ThreadID, req.WorktreeID)
	if err != nil {
		return plugins.MergeResult{}, err
	}

	// Atomically consume the single-use merge intent and verify exact target binding.
	var intent storedMergeIntent
	now := s.now()
	err = lockscope.WithMutexLock(&s.mu, func() error {
		found, ok := s.mergeIntents[token]
		if !ok {
			return fmt.Errorf("%w: invalid or already used merge_token", plugins.ErrHumanMergeRequired)
		}
		delete(s.mergeIntents, token)
		if now.After(found.ExpiresAt) {
			return fmt.Errorf("%w: merge_token expired", plugins.ErrHumanMergeRequired)
		}
		if found.ProjectID != projectID || found.Provider != remote.ProviderName || found.Repo != remote.Repo || found.Number != req.Number || found.Method != method {
			return fmt.Errorf("%w: merge_token does not match requested PR target or method", ErrTargetMismatch)
		}
		if exp := strings.TrimSpace(req.ExpectedHeadSHA); exp != "" && found.HeadSHA != "" && exp != found.HeadSHA {
			return fmt.Errorf("%w: head SHA mismatch", ErrTargetMismatch)
		}
		intent = found
		return nil
	})
	if err != nil {
		return plugins.MergeResult{}, err
	}

	mergeReq := plugins.MergePullRequestRequest{
		Repo:        remote.Repo,
		Number:      req.Number,
		HeadSHA:     intent.HeadSHA,
		Method:      method,
		Actor:       req.Actor,
		ActorID:     strings.TrimSpace(req.ActorID),
		CommitTitle: strings.TrimSpace(req.CommitTitle),
	}
	if err := pluginrules.DecideMergeAuthorization(mergeReq); err != nil {
		return plugins.MergeResult{}, err
	}
	res, err := provider.MergePullRequest(ctx, mergeReq)
	if err != nil {
		return plugins.MergeResult{}, err
	}
	if res.Merged {
		if updated, gerr := provider.GetPullRequest(ctx, remote.Repo, req.Number); gerr == nil {
			_, _ = s.syncPRCache(ctx, projectID, req.ThreadID, req.WorktreeID, remote.ProviderName, updated, 0, false, false)
		}
		s.emitUpdated(projectID, req.ThreadID, remote.ProviderName, req.Number, "merged")
	}
	return res, nil
}

// PRCommentApprovalExecutor returns an approval-card executor for conduit_pr_comment
// that strictly validates the approved provider and repository before posting.
func (s *Service) PRCommentApprovalExecutor() domainapprovals.ActionExecutor {
	return domainapprovals.ExecutorFunc(func(ctx context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
		var args struct {
			Provider  string `json:"provider"`
			Repo      string `json:"repo"`
			PRID      string `json:"pr_id"`
			Number    int    `json:"number"`
			CommentID string `json:"comment_id"`
			Body      string `json:"body"`
		}
		if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &args); err != nil {
			return domainapprovals.ActionExecutionResult{Summary: "invalid PR comment arguments"}, err
		}
		num := args.Number
		if num <= 0 && args.PRID != "" {
			parsed, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(args.PRID), "#"))
			if err == nil {
				num = parsed
			}
		}
		if num <= 0 {
			return domainapprovals.ActionExecutionResult{Summary: "missing PR number"}, fmt.Errorf("%w: missing PR number", ErrInvalidRequest)
		}
		provider, remote, err := s.resolveProvider(ctx, card.ProjectID, card.ThreadID, "")
		if err != nil {
			return domainapprovals.ActionExecutionResult{Summary: err.Error()}, err
		}
		if approvedProv := strings.ToLower(strings.TrimSpace(args.Provider)); approvedProv != "" && approvedProv != strings.ToLower(remote.ProviderName) {
			mismatchErr := fmt.Errorf("%w: approval bound to provider %q, but project uses %q", ErrTargetMismatch, approvedProv, remote.ProviderName)
			return domainapprovals.ActionExecutionResult{Summary: mismatchErr.Error()}, mismatchErr
		}
		if approvedRepo := strings.TrimSpace(args.Repo); approvedRepo != "" && !strings.EqualFold(approvedRepo, remote.Repo) {
			mismatchErr := fmt.Errorf("%w: approval bound to repo %q, but project uses %q", ErrTargetMismatch, approvedRepo, remote.Repo)
			return domainapprovals.ActionExecutionResult{Summary: mismatchErr.Error()}, mismatchErr
		}
		created, err := provider.ReplyReviewComment(ctx, remote.Repo, num, strings.TrimSpace(args.CommentID), strings.TrimSpace(args.Body))
		if err != nil {
			return domainapprovals.ActionExecutionResult{Summary: err.Error()}, err
		}
		s.emitUpdated(card.ProjectID, card.ThreadID, remote.ProviderName, num, "commented")
		outJSON, _ := json.Marshal(created)
		return domainapprovals.ActionExecutionResult{
			OutputJSON: string(outJSON),
			Summary:    fmt.Sprintf("Posted comment %s on %s %s PR #%d", created.ID, remote.ProviderName, remote.Repo, num),
		}, nil
	})
}

func (s *Service) hydratePullRequest(
	ctx context.Context,
	provider plugins.GitHostProvider,
	remote DetectedRemote,
	summary plugins.PullRequest,
	projectID, threadID, worktreeID string,
	bindThread bool,
) PullRequestDetail {
	pr := summary
	if full, err := provider.GetPullRequest(ctx, remote.Repo, summary.Number); err == nil {
		pr = full
	}

	ref := pr.HeadSHA
	if ref == "" {
		ref = pr.HeadBranch
	}
	ci := plugins.CIStatus{
		Repo:    remote.Repo,
		Ref:     ref,
		Overall: pr.CIState,
	}
	if ref != "" {
		if fetchedCI, err := provider.GetCIStatus(ctx, remote.Repo, ref); err == nil {
			ci = fetchedCI
			if fetchedCI.Overall != "" {
				pr.CIState = fetchedCI.Overall
			}
		} else {
			ci.Partial = true
			ci.Warning = "CI status unavailable: " + err.Error()
		}
	}
	if ci.Overall == "" {
		ci.Overall = "unknown"
	}

	comments, commentsErr := provider.ListReviewComments(ctx, remote.Repo, pr.Number)
	commentsLoaded := commentsErr == nil
	var commentsErrMsg string
	if commentsErr != nil {
		commentsErrMsg = commentsErr.Error()
		comments = []plugins.ReviewComment{}
	} else if comments == nil {
		comments = []plugins.ReviewComment{}
	}
	unresolved := 0
	for _, c := range comments {
		if !c.Resolved {
			unresolved++
		}
	}

	cachedID, cacheErr := s.syncPRCache(ctx, projectID, threadID, worktreeID, remote.ProviderName, pr, unresolved, commentsLoaded, bindThread)
	cacheWarn := ""
	if cacheErr != nil {
		cacheWarn = cacheErr.Error()
	}
	return PullRequestDetail{
		PR:            pr,
		CI:            ci,
		Comments:      comments,
		CommentsError: commentsErrMsg,
		Provider:      remote.ProviderName,
		UnresolvedCnt: unresolved,
		MatchesBranch: bindThread,
		CachedID:      cachedID,
		CacheWarning:  cacheWarn,
	}
}

func (s *Service) syncPRCache(
	ctx context.Context,
	projectID, threadID, worktreeID, providerName string,
	pr plugins.PullRequest,
	unresolved int,
	commentsLoaded bool,
	bindThread bool,
) (string, error) {
	if s.cache == nil || pr.Number <= 0 {
		return "", nil
	}
	prov := projectstate.PRProviderGitHub
	if strings.EqualFold(providerName, "gitlab") {
		prov = projectstate.PRProviderGitLab
	}
	extID := strconv.Itoa(pr.Number)
	var existing *projectstate.PullRequestCache
	if list, err := s.cache.ListPullRequests(ctx, projectstate.PRFilter{ProjectID: projectID}); err == nil {
		for i := range list {
			if list[i].Provider == prov && list[i].ExternalID == extID {
				existing = &list[i]
				break
			}
		}
	}

	var rowID string
	var expectedVersion int64
	resolvedThreadID := ""
	resolvedWorktreeID := ""
	unresolvedCount := int64(unresolved)

	if existing != nil {
		rowID = existing.ID
		expectedVersion = existing.Version
		// Preserve existing thread/worktree ownership unless this PR has no owner yet
		// and the current thread explicitly matched/created it.
		resolvedThreadID = existing.ThreadID
		resolvedWorktreeID = existing.WorktreeID
		if bindThread {
			if resolvedThreadID == "" && threadID != "" {
				resolvedThreadID = threadID
			}
			if resolvedWorktreeID == "" && worktreeID != "" {
				resolvedWorktreeID = worktreeID
			}
		}
		if !commentsLoaded {
			unresolvedCount = existing.UnresolvedReviewCount
		}
	} else {
		genID, err := id.New("pr")
		if err != nil {
			return "", fmt.Errorf("generate pr cache id: %w", err)
		}
		rowID = genID
		if bindThread {
			resolvedThreadID = threadID
			resolvedWorktreeID = worktreeID
		}
	}

	row := projectstate.PullRequestCache{
		ID:                     rowID,
		ProjectID:              projectID,
		ThreadID:               resolvedThreadID,
		WorktreeID:             resolvedWorktreeID,
		Provider:               prov,
		ExternalID:             extID,
		URL:                    pr.URL,
		Title:                  pr.Title,
		HeadBranch:             pr.HeadBranch,
		BaseBranch:             pr.BaseBranch,
		State:                  mapPRState(pr),
		CIStatus:               mapCIStatus(pr.CIState),
		HasMergeConflicts:      pr.HasConflicts,
		UnresolvedReviewCount:  unresolvedCount,
		RedactionPolicyVersion: redaction.PolicyVersion,
		SyncedAt:               s.now(),
	}
	saved, err := s.cache.UpsertPullRequest(ctx, row, expectedVersion)
	if err != nil {
		return "", fmt.Errorf("cache pull request #%d: %w", pr.Number, err)
	}
	return saved.ID, nil
}

func (s *Service) resolveProvider(ctx context.Context, projectID, threadID, worktreeID string) (plugins.GitHostProvider, DetectedRemote, error) {
	repoRoot, _, _, _, err := s.resolveWorkspaceContext(ctx, projectID, threadID, worktreeID, "")
	if err != nil {
		return nil, DetectedRemote{}, err
	}
	remote, err := s.remotes.DetectRemote(ctx, repoRoot)
	if err != nil {
		return nil, DetectedRemote{}, fmt.Errorf("%w: %v", ErrRemoteNotDetected, err)
	}
	provider, err := s.plugins.GitHostProvider(remote.PluginID)
	if err != nil {
		return nil, DetectedRemote{}, fmt.Errorf("%w: %v", ErrProviderNotReady, err)
	}
	return provider, remote, nil
}

func (s *Service) resolveWorkspaceContext(
	ctx context.Context,
	projectID, threadID, worktreeID, branchOverride string,
) (repoRoot, branch, baseBranch, resolvedWTID string, err error) {
	if s.projects == nil {
		return "", "", "", "", errors.New("project root resolver unavailable")
	}
	repoRoot, err = s.projects.ResolveProjectRoot(ctx, projectID)
	if err != nil {
		return "", "", "", "", err
	}

	resolvedWTID = worktreeID
	if s.cache != nil && (threadID != "" || worktreeID != "") {
		if wts, werr := s.cache.ListWorktrees(ctx, projectID, threadID); werr == nil {
			for _, wt := range wts {
				if worktreeID != "" && wt.ID == worktreeID {
					resolvedWTID = wt.ID
					if wt.BranchName != "" {
						branch = wt.BranchName
					}
					if wt.BaseBranch != "" {
						baseBranch = wt.BaseBranch
					}
					if wt.CanonicalPath != "" {
						repoRoot = wt.CanonicalPath
					}
					break
				}
				if worktreeID == "" && wt.Role == projectstate.WorktreeIntegration {
					resolvedWTID = wt.ID
					if wt.BranchName != "" {
						branch = wt.BranchName
					}
					if wt.BaseBranch != "" {
						baseBranch = wt.BaseBranch
					}
					if wt.CanonicalPath != "" {
						repoRoot = wt.CanonicalPath
					}
				}
			}
		}
	}

	if branchOverride != "" {
		branch = branchOverride
	}
	if branch == "" && s.remotes != nil {
		if detected, berr := s.remotes.CurrentBranch(ctx, repoRoot); berr == nil {
			branch = detected
		}
	}
	if baseBranch == "" && s.remotes != nil {
		baseBranch = s.remotes.DefaultBaseBranch(ctx, repoRoot)
	}
	if baseBranch == "" {
		baseBranch = "main"
	}
	return repoRoot, branch, baseBranch, resolvedWTID, nil
}

// CIFailure is the payload of EventCIFailed.
type CIFailure struct {
	ProjectID string   `json:"project_id"`
	ThreadID  string   `json:"thread_id"`
	Branch    string   `json:"branch"`
	PRNumber  int      `json:"pr_number"`
	Checks    []string `json:"checks"`
	Summary   string   `json:"ci_summary"`
}

func (s *Service) emitUpdated(projectID, threadID, provider string, number int, action string) {
	if s.publishLive == nil {
		return
	}
	s.publishLive(EventPRUpdated, map[string]any{
		"project_id": projectID,
		"thread_id":  threadID,
		"provider":   provider,
		"number":     number,
		"action":     action,
	})
}

func normalizeMergeMethod(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "squash":
		return "squash"
	case "merge":
		return "merge"
	case "rebase":
		return "rebase"
	default:
		return ""
	}
}

func mapPRState(pr plugins.PullRequest) projectstate.PRState {
	if pr.Draft && strings.EqualFold(pr.State, "open") {
		return projectstate.PRStateDraft
	}
	switch strings.ToLower(strings.TrimSpace(pr.State)) {
	case "draft":
		return projectstate.PRStateDraft
	case "merged":
		return projectstate.PRStateMerged
	case "closed":
		return projectstate.PRStateClosed
	default:
		return projectstate.PRStateOpen
	}
}

func mapCIStatus(s string) projectstate.CIStatus {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "passing", "success":
		return projectstate.CIPassing
	case "failing", "failure", "error":
		return projectstate.CIFailing
	case "pending", "running", "queued":
		return projectstate.CIPending
	default:
		return projectstate.CIUnknown
	}
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not configured") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "(401)") ||
		strings.Contains(lower, "bad credentials") ||
		strings.Contains(lower, "token")
}

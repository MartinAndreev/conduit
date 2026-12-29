// Package threads composes Conduit's application procedures for free threads,
// 1:1 task-linked threads, hybrid Git worktrees (integration + parallel child),
// canonical path fencing, safe merge-back, dirty deletion protection, and
// daemon restart reconciliation (CON-8 / spec 017).
package threads

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domain "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

const (
	EventThreadCreated     = "thread.created"
	EventThreadUpdated     = "thread.updated"
	EventThreadPromoted    = "thread.promoted"
	EventThreadArchived    = "thread.archived"
	EventWorktreeCreated   = "worktree.created"
	EventWorktreeUpdated   = "worktree.updated"
	EventWorktreeMerged    = "worktree.merged"
	EventWorktreeConflict  = "worktree.conflict"
	EventWorktreeDeleted   = "worktree.deleted"
	EventWorktreeReconcile = "worktree.reconciled"
)

// stoppedSessionTimeout is how long archiving waits for bots that it stopped.
const stoppedSessionTimeout = 5 * time.Second

// ArchiveThreadResult is the archived thread and what is left of it on the disk.
type ArchiveThreadResult struct {
	domain.Thread
	KeptWorktrees []KeptWorktree `json:"kept_worktrees,omitempty"`
}

// KeptWorktree is a worktree that archiving did not delete.
type KeptWorktree struct {
	WorktreeID string           `json:"worktree_id"`
	Branch     string           `json:"branch"`
	Path       string           `json:"path"`
	Reason     rules.KeptReason `json:"reason"`
}

// ThreadNotifier posts system notices into a thread's group chat (e.g. when a
// child worktree merge-back encounters conflicts).
type ThreadNotifier interface {
	NotifyThreadSystemMessage(ctx context.Context, projectID, threadID, message string) error
}

// Config injects ports and runtime configuration for the threads Service.
type Config struct {
	Store             domain.Store
	WorktreeCache     domain.WorktreeCachePort
	Todos             projectstate.TodoStore
	Handovers         projectstate.HandoverStore
	CrossLinks        projectstate.CrossLinkStore
	Projects          bots.ProjectPathResolver
	Git               domain.GitWorktreePort
	Notifier          ThreadNotifier
	CancelThreadTurns func(ctx context.Context, projectID, threadID string)
	DataDir           string
	ProjectPolicies   map[string]domain.ProjectWorktreePolicy
	Now               func() time.Time
	NewID             func(prefix string) (string, error)
	PublishLive       func(kind string, payload any)
}

// Service owns all thread and hybrid worktree application procedures.
type Service struct {
	store         domain.Store
	worktrees     domain.WorktreeCachePort
	todos         projectstate.TodoStore
	handovers     projectstate.HandoverStore
	crossLinks    projectstate.CrossLinkStore
	projects      bots.ProjectPathResolver
	git           domain.GitWorktreePort
	notifier          ThreadNotifier
	cancelThreadTurns func(ctx context.Context, projectID, threadID string)
	dataDir           string
	nowFn         func() time.Time
	newIDFn       func(prefix string) (string, error)
	publishLive   func(kind string, payload any)

	mu                      sync.Mutex
	projectPolicies         map[string]domain.ProjectWorktreePolicy
	activeIntegrationWriter map[string]string        // "projectID\x00threadID" -> botID
	activeWorktreeSessions  map[string]int           // worktreeID -> active session count
	mergeLocks              map[string]chan struct{} // integrationWorktreeID -> 1-buffered semaphore
}

// NewService constructs a Service with safe defaults.
func NewService(cfg Config) *Service {
	gitPort := cfg.Git
	if gitPort == nil {
		gitPort = worktreeinfra.GitAdapter{}
	}
	policies := make(map[string]domain.ProjectWorktreePolicy, len(cfg.ProjectPolicies))
	for k, v := range cfg.ProjectPolicies {
		policies[k] = v
	}
	return &Service{
		store:                   cfg.Store,
		worktrees:               cfg.WorktreeCache,
		todos:                   cfg.Todos,
		handovers:               cfg.Handovers,
		crossLinks:              cfg.CrossLinks,
		projects:                cfg.Projects,
		git:                     gitPort,
		notifier:                cfg.Notifier,
		cancelThreadTurns:       cfg.CancelThreadTurns,
		dataDir:                 cfg.DataDir,
		nowFn:                   cfg.Now,
		newIDFn:                 cfg.NewID,
		publishLive:             cfg.PublishLive,
		projectPolicies:         policies,
		activeIntegrationWriter: make(map[string]string),
		activeWorktreeSessions:  make(map[string]int),
		mergeLocks:              make(map[string]chan struct{}),
	}
}

func (s *Service) SetNotifier(n ThreadNotifier) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.notifier = n
		return nil
	})
}

func (s *Service) SetTurnCanceller(fn func(ctx context.Context, projectID, threadID string)) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.cancelThreadTurns = fn
		return nil
	})
}

// SetProjectWorktreePolicy configures an optional per-project worktree layout
// override (default conduit_home vs sibling directory).
func (s *Service) SetProjectWorktreePolicy(projectID string, policy domain.ProjectWorktreePolicy) error {
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return fmt.Errorf("%w: project_id is required", domain.ErrInvalidRequest)
	}
	if policy.LayoutMode != "" && !domain.ValidWorktreeLayoutMode(policy.LayoutMode) {
		return fmt.Errorf("%w: invalid worktree layout mode %q", domain.ErrInvalidRequest, policy.LayoutMode)
	}
	return lockscope.WithMutexLock(&s.mu, func() error {
		s.projectPolicies[pid] = policy
		return nil
	})
}

func (s *Service) policyForProject(projectID string) domain.ProjectWorktreePolicy {
	var p domain.ProjectWorktreePolicy
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		p = s.projectPolicies[projectID]
		return nil
	})
	return p
}

func (s *Service) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID(prefix string) (string, error) {
	if s.newIDFn != nil {
		return s.newIDFn(prefix)
	}
	return id.New(prefix)
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func (s *Service) notifyThread(ctx context.Context, projectID, threadID, message string) {
	var n ThreadNotifier
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		n = s.notifier
		return nil
	})
	if n != nil {
		_ = n.NotifyThreadSystemMessage(ctx, projectID, threadID, message)
	}
}

// CreateThreadRequest creates a free thread or a 1:1 task-linked thread.
type CreateThreadRequest struct {
	ProjectID         string                `json:"project_id"`
	Title             string                `json:"title"`
	Slug              string                `json:"slug,omitempty"`
	Kind              domain.ThreadKind     `json:"kind,omitempty"`
	BaseBranch        string                `json:"base_branch,omitempty"`
	LinkedTaskKind    domain.LinkedTaskKind `json:"linked_task_kind,omitempty"`
	LinkedTaskID      string                `json:"linked_task_id,omitempty"`
	ProvisionWorktree bool                  `json:"provision_worktree,omitempty"`
	RepoRootOverride  string                `json:"repo_root_override,omitempty"`
}

// ThreadDetail bundles a thread with its worktrees, TODOs, latest handover, and
// cached PRs for thread inspection and restart recovery.
type ThreadDetail struct {
	Thread         domain.Thread                   `json:"thread"`
	Worktrees      []domain.WorktreeView           `json:"worktrees,omitempty"`
	Todos          []projectstate.Todo             `json:"todos,omitempty"`
	LatestHandover *projectstate.Handover          `json:"latest_handover,omitempty"`
	PullRequests   []projectstate.PullRequestCache `json:"pull_requests,omitempty"`
}

// CreateThread creates a free thread (no Kanban card / worktree required) or a
// task thread (bound 1:1 to a Kanban card or external story with a provisioned
// integration worktree).
func (s *Service) CreateThread(ctx context.Context, req CreateThreadRequest) (ThreadDetail, error) {
	if s.store == nil {
		return ThreadDetail{}, fmt.Errorf("%w: thread store is not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	title := strings.TrimSpace(req.Title)
	if pid == "" || len(pid) > domain.MaxIdentityBytes {
		return ThreadDetail{}, fmt.Errorf("%w: project_id must be 1..256 bytes", domain.ErrInvalidRequest)
	}
	if title == "" || len(title) > domain.MaxTitleBytes {
		return ThreadDetail{}, fmt.Errorf("%w: title must be 1..512 bytes", domain.ErrInvalidRequest)
	}

	kind := req.Kind
	if kind == "" {
		if req.LinkedTaskKind != "" || strings.TrimSpace(req.LinkedTaskID) != "" {
			kind = domain.ThreadKindTask
		} else {
			kind = domain.ThreadKindFree
		}
	}
	if !domain.ValidThreadKind(kind) {
		return ThreadDetail{}, fmt.Errorf("%w: invalid thread kind %q", domain.ErrInvalidRequest, kind)
	}

	taskKind := domain.LinkedTaskKind(strings.TrimSpace(string(req.LinkedTaskKind)))
	taskID := strings.TrimSpace(req.LinkedTaskID)
	if (taskKind == "") != (taskID == "") {
		return ThreadDetail{}, fmt.Errorf("%w: linked_task_kind and linked_task_id must be set together", domain.ErrInvalidRequest)
	}
	if taskKind != "" && !domain.ValidLinkedTaskKind(taskKind) {
		return ThreadDetail{}, fmt.Errorf("%w: invalid linked_task_kind %q", domain.ErrInvalidRequest, taskKind)
	}

	slug := domain.NormalizeSlug(req.Slug)
	if slug == "" {
		slug = domain.NormalizeSlug(title)
	}
	tid, err := s.newID("thr")
	if err != nil {
		return ThreadDetail{}, err
	}
	if slug == "" {
		slug = domain.NormalizeSlug(tid)
	}

	now := s.now()
	created, err := s.store.CreateThread(ctx, domain.Thread{
		ID:             tid,
		ProjectID:      pid,
		Kind:           kind,
		Status:         domain.ThreadStatusActive,
		Title:          title,
		Slug:           slug,
		BaseBranch:     strings.TrimSpace(req.BaseBranch),
		LinkedTaskKind: taskKind,
		LinkedTaskID:   taskID,
		Version:        1,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		return ThreadDetail{}, err
	}

	if taskKind != "" && s.crossLinks != nil {
		s.recordTaskCrossLink(ctx, pid, created.ID, taskKind, taskID, now)
	}

	var worktrees []domain.WorktreeView
	if kind == domain.ThreadKindTask || req.ProvisionWorktree {
		wtView, werr := s.EnsureIntegrationWorktree(ctx, EnsureIntegrationWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         created.ID,
			BaseBranch:       req.BaseBranch,
			RepoRootOverride: req.RepoRootOverride,
		})
		if werr != nil {
			// Roll back / archive the newly inserted thread row and release its slug
			// and task link so a failed worktree provision never leaves an active ghost
			// thread or blocks a retry with the same title/task (T4).
			rollbackTime := s.now()
			created.Status = domain.ThreadStatusArchived
			created.Slug = created.Slug + "-failed-" + created.ID
			created.LinkedTaskKind = ""
			created.LinkedTaskID = ""
			created.ArchivedAt = &rollbackTime
			created.UpdatedAt = rollbackTime
			_, _ = s.store.UpdateThread(context.WithoutCancel(ctx), created, created.Version)
			return ThreadDetail{}, werr
		}
		if refreshed, gerr := s.store.GetThread(ctx, pid, created.ID); gerr == nil {
			created = refreshed
		}
		worktrees = append(worktrees, wtView)
	}

	s.emit(EventThreadCreated, created)
	return ThreadDetail{
		Thread:    created,
		Worktrees: worktrees,
	}, nil
}

// GetThread returns one thread along with its worktrees, TODOs, latest
// handover checkpoint, and cached PRs.
func (s *Service) GetThread(ctx context.Context, projectID, threadID string) (ThreadDetail, error) {
	if s.store == nil {
		return ThreadDetail{}, fmt.Errorf("%w: thread store is not configured", domain.ErrInvalidRequest)
	}
	th, err := s.store.GetThread(ctx, strings.TrimSpace(projectID), strings.TrimSpace(threadID))
	if err != nil {
		return ThreadDetail{}, err
	}
	return s.hydrateThreadDetail(ctx, th)
}

// ListThreads lists threads for a project filtered by kind/status.
func (s *Service) ListThreads(ctx context.Context, filter domain.ThreadFilter) ([]domain.Thread, error) {
	if s.store == nil {
		return nil, fmt.Errorf("%w: thread store is not configured", domain.ErrInvalidRequest)
	}
	filter.ProjectID = strings.TrimSpace(filter.ProjectID)
	if filter.ProjectID == "" {
		return nil, fmt.Errorf("%w: project_id is required", domain.ErrInvalidRequest)
	}
	return s.store.ListThreads(ctx, filter)
}

// PromoteThreadRequest promotes a free thread to a task/PR-ready thread.
type PromoteThreadRequest struct {
	ProjectID        string                `json:"project_id"`
	ThreadID         string                `json:"thread_id"`
	Title            string                `json:"title,omitempty"`
	BaseBranch       string                `json:"base_branch,omitempty"`
	LinkedTaskKind   domain.LinkedTaskKind `json:"linked_task_kind,omitempty"`
	LinkedTaskID     string                `json:"linked_task_id,omitempty"`
	RepoRootOverride string                `json:"repo_root_override,omitempty"`
}

// PromoteThreadResult reports the promotion decision and updated thread detail.
type PromoteThreadResult struct {
	Decision domain.ThreadPromotionDecision `json:"decision"`
	Detail   ThreadDetail                   `json:"detail"`
}

// PromoteThread converts a free thread into a task thread, optionally links it
// 1:1 to a Kanban card or external story, and ensures its integration worktree
// is provisioned.
func (s *Service) PromoteThread(ctx context.Context, req PromoteThreadRequest) (PromoteThreadResult, error) {
	if s.store == nil {
		return PromoteThreadResult{}, fmt.Errorf("%w: thread store is not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	current, err := s.store.GetThread(ctx, pid, tid)
	if err != nil {
		return PromoteThreadResult{}, err
	}

	decision := rules.DecideThreadPromotion(rules.ThreadPromotionFacts{
		CurrentKind:    current.Kind,
		CurrentStatus:  current.Status,
		LinkedTaskKind: req.LinkedTaskKind,
		LinkedTaskID:   req.LinkedTaskID,
	})
	if decision.Kind == rules.PromotionRejected {
		return PromoteThreadResult{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, decision.Reason)
	}

	now := s.now()
	changed := false
	if decision.Kind == rules.PromotionAllowed {
		current.Kind = domain.ThreadKindTask
		current.PromotedAt = &now
		changed = true
	}
	if t := strings.TrimSpace(req.Title); t != "" && t != current.Title {
		if len(t) > domain.MaxTitleBytes {
			return PromoteThreadResult{Decision: decision}, fmt.Errorf("%w: title exceeds 512 bytes", domain.ErrInvalidRequest)
		}
		current.Title = t
		changed = true
	}
	if req.LinkedTaskKind != "" && strings.TrimSpace(req.LinkedTaskID) != "" {
		current.LinkedTaskKind = req.LinkedTaskKind
		current.LinkedTaskID = strings.TrimSpace(req.LinkedTaskID)
		changed = true
	}
	if b := strings.TrimSpace(req.BaseBranch); b != "" && current.BaseBranch == "" {
		current.BaseBranch = b
		changed = true
	}

	if changed {
		current.UpdatedAt = now
		current, err = s.store.UpdateThread(ctx, current, current.Version)
		if err != nil {
			return PromoteThreadResult{Decision: decision}, err
		}
		if current.LinkedTaskKind != "" && current.LinkedTaskID != "" && s.crossLinks != nil {
			s.recordTaskCrossLink(ctx, pid, current.ID, current.LinkedTaskKind, current.LinkedTaskID, now)
		}
	}

	if current.IntegrationWorktreeID == "" {
		if _, werr := s.EnsureIntegrationWorktree(ctx, EnsureIntegrationWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         current.ID,
			BaseBranch:       current.BaseBranch,
			RepoRootOverride: req.RepoRootOverride,
		}); werr != nil {
			return PromoteThreadResult{Decision: decision}, werr
		}
		if refreshed, gerr := s.store.GetThread(ctx, pid, current.ID); gerr == nil {
			current = refreshed
		}
	}

	detail, err := s.hydrateThreadDetail(ctx, current)
	if err != nil {
		return PromoteThreadResult{Decision: decision}, err
	}
	if decision.Kind == rules.PromotionAllowed || changed {
		s.emit(EventThreadPromoted, detail.Thread)
	}
	return PromoteThreadResult{Decision: decision, Detail: detail}, nil
}

// ArchiveThread marks an active thread as archived, stops any running turns,
// and deletes the folders of its worktrees. A folder with work that is not on its
// branch stays, and the result names it.
func (s *Service) ArchiveThread(ctx context.Context, projectID, threadID string) (ArchiveThreadResult, error) {
	if s.store == nil {
		return ArchiveThreadResult{}, fmt.Errorf("%w: thread store is not configured", domain.ErrInvalidRequest)
	}
	th, err := s.store.GetThread(ctx, strings.TrimSpace(projectID), strings.TrimSpace(threadID))
	if err != nil {
		return ArchiveThreadResult{}, err
	}
	alreadyArchived := th.Status == domain.ThreadStatusArchived
	var cancelFn func(context.Context, string, string)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cancelFn = s.cancelThreadTurns
		return nil
	})
	if cancelFn != nil {
		cancelFn(ctx, th.ProjectID, th.ID)
	}

	saved := th
	if !alreadyArchived {
		now := s.now()
		th.Status = domain.ThreadStatusArchived
		th.ArchivedAt = &now
		th.UpdatedAt = now
		saved, err = s.store.UpdateThread(ctx, th, th.Version)
		if err != nil {
			return ArchiveThreadResult{}, err
		}
	}

	kept := s.removeArchivedWorktrees(ctx, saved.ProjectID, saved.ID)
	if refreshed, gerr := s.store.GetThread(ctx, saved.ProjectID, saved.ID); gerr == nil {
		saved = refreshed
	}
	if !alreadyArchived {
		s.emit(EventThreadArchived, saved)
	}
	return ArchiveThreadResult{Thread: saved, KeptWorktrees: kept}, nil
}

// removeArchivedWorktrees removes the folders of an archived thread, children
// first, and returns the ones that stay. The branches always stay. Archiving is
// not a permission to lose work, so nothing is forced here.
func (s *Service) removeArchivedWorktrees(ctx context.Context, projectID, threadID string) []KeptWorktree {
	if s.worktrees == nil {
		return nil
	}
	wts, err := s.worktrees.ListWorktrees(ctx, projectID, threadID)
	if err != nil {
		slog.Warn("the worktrees of an archived thread stay", "thread_id", threadID, "error", err)
		return nil
	}
	s.waitForSessions(ctx, wts)
	slices.SortStableFunc(wts, func(a, b projectstate.WorktreeCache) int {
		return isIntegration(a) - isIntegration(b)
	})
	var kept []KeptWorktree
	for _, wt := range wts {
		res, err := s.DeleteWorktree(ctx, DeleteWorktreeRequest{ProjectID: projectID, WorktreeID: wt.ID, OnlyIfSaved: true})
		if err == nil || errors.Is(err, domain.ErrNotFound) {
			continue
		}
		reason := rules.KeptReasonOf(res.Decision.Kind)
		if reason == rules.KeptFailed {
			slog.Warn("a worktree of an archived thread stays", "worktree_id", wt.ID, "error", err)
		}
		kept = append(kept, KeptWorktree{WorktreeID: wt.ID, Branch: wt.BranchName, Path: wt.CanonicalPath, Reason: reason})
	}
	return kept
}

func isIntegration(wt projectstate.WorktreeCache) int {
	if wt.Role == projectstate.WorktreeChild {
		return 0
	}
	return 1
}

// waitForSessions gives the bots that were just stopped a moment to let go.
func (s *Service) waitForSessions(ctx context.Context, wts []projectstate.WorktreeCache) {
	ctx, cancel := context.WithTimeout(ctx, stoppedSessionTimeout)
	defer cancel()
	for slices.ContainsFunc(wts, func(wt projectstate.WorktreeCache) bool { return s.activeSessionCount(wt.ID) > 0 }) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// CheckPRMergeAllowed enforces spec 017's hard boundary that PR merge into the
// target branch is always an explicit human action and never executable by bots
// or MCP tools.
func (s *Service) CheckPRMergeAllowed(facts domain.PRMergeGuardFacts) (domain.PRMergeGuardDecision, error) {
	decision := rules.DecidePRMergeGuard(facts)
	if decision.Kind != rules.PRMergeHumanEligible {
		return decision, fmt.Errorf("%w: %s", domain.ErrPRMergeForbidden, decision.Reason)
	}
	return decision, nil
}

func (s *Service) hydrateThreadDetail(ctx context.Context, th domain.Thread) (ThreadDetail, error) {
	detail := ThreadDetail{Thread: th}
	if s.worktrees != nil {
		wts, err := s.ListThreadWorktrees(ctx, th.ProjectID, th.ID)
		if err != nil {
			return ThreadDetail{}, err
		}
		detail.Worktrees = wts
		prs, err := s.worktrees.ListPullRequests(ctx, projectstate.PRFilter{
			ProjectID: th.ProjectID,
			ThreadID:  th.ID,
			Limit:     20,
		})
		if err != nil {
			return ThreadDetail{}, err
		}
		detail.PullRequests = prs
	}
	if s.todos != nil {
		todos, err := s.todos.ListByThread(ctx, th.ProjectID, th.ID, projectstate.TodoFilter{})
		if err != nil {
			return ThreadDetail{}, err
		}
		detail.Todos = todos
	}
	if s.handovers != nil {
		h, err := s.handovers.GetLatest(ctx, th.ProjectID, th.ID)
		if err == nil {
			detail.LatestHandover = &h
		} else if !errors.Is(err, projectstate.ErrNotFound) {
			return ThreadDetail{}, err
		}
	}
	return detail, nil
}

func (s *Service) recordTaskCrossLink(ctx context.Context, projectID, threadID string, kind domain.LinkedTaskKind, taskID string, now time.Time) {
	if s.crossLinks == nil {
		return
	}
	linkID, err := s.newID("lnk")
	if err != nil {
		return
	}
	toKind := projectstate.LinkKanbanCard
	if kind == domain.LinkedTaskExternalStory {
		toKind = projectstate.LinkExternalStory
	}
	_, _ = s.crossLinks.AddLink(ctx, projectstate.CrossLink{
		ID:             linkID,
		ProjectID:      projectID,
		FromKind:       projectstate.LinkThread,
		FromID:         threadID,
		ToKind:         toKind,
		ToID:           taskID,
		Relation:       projectstate.LinkImplements,
		CreatedByActor: projectstate.ActorSystem,
		CreatedByID:    "conduit-threads",
		CreatedAt:      now,
	})
}

func (s *Service) resolveProjectRepoRoot(ctx context.Context, projectID, override string) (string, error) {
	candidate := strings.TrimSpace(override)
	if candidate == "" && s.projects != nil {
		path, found, err := s.projects.ProjectCanonicalPath(ctx, projectID)
		if err != nil {
			return "", err
		}
		if found {
			candidate = path
		}
	}
	if candidate == "" {
		return "", fmt.Errorf("%w: project %q has no resolved repository path", domain.ErrProjectPathNotFound, projectID)
	}
	return s.git.CanonicalizeExistingPath(ctx, candidate)
}

func threadKey(projectID, threadID string) string {
	return projectID + "\x00" + threadID
}

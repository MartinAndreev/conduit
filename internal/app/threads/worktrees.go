package threads

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domain "github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

// EnsureIntegrationWorktreeRequest provisions (or returns the existing) main
// integration worktree for a thread.
type EnsureIntegrationWorktreeRequest struct {
	ProjectID        string `json:"project_id"`
	ThreadID         string `json:"thread_id"`
	BaseBranch       string `json:"base_branch,omitempty"`
	RepoRootOverride string `json:"repo_root_override,omitempty"`
}

// CreateChildWorktreeRequest creates an isolated child worktree branched from
// the current HEAD of the thread's integration worktree.
type CreateChildWorktreeRequest struct {
	ProjectID        string `json:"project_id"`
	ThreadID         string `json:"thread_id"`
	BotID            string `json:"bot_id,omitempty"`
	ChildSlug        string `json:"child_slug,omitempty"`
	RepoRootOverride string `json:"repo_root_override,omitempty"`
}

// AllocateWorktreeRequest requests hybrid worktree allocation for a bot turn.
type AllocateWorktreeRequest struct {
	ProjectID           string
	ThreadID            string
	BotID               string
	BotRole             mcprules.Role
	WorkspaceWritable   bool
	ParallelWriterCount int
	ForceIsolatedChild  bool
	RepoRootOverride    string
}

// WorktreeAllocationLease is the active fenced worktree assignment returned to
// a bot turn caller. Callers MUST invoke Release() when the turn finishes.
type WorktreeAllocationLease struct {
	Decision      domain.WorktreeAllocationDecision
	WorktreeID    string
	CanonicalPath string
	BranchName    string
	HeadCommitSHA string
	Role          projectstate.WorktreeRole
	Dirty         bool
	Release       func()
}

// FenceWorktreeRequest checks canonical path, git toplevel, branch, scope, and
// availability before launching a harness session.
type FenceWorktreeRequest struct {
	ProjectID        string
	ThreadID         string
	WorktreeID       string
	RepoRootOverride string
}

// MergeBackRequest merges a child worktree's commits back into its parent
// integration worktree safely.
type MergeBackRequest struct {
	ProjectID        string `json:"project_id"`
	ChildWorktreeID  string `json:"child_worktree_id"`
	CommitMessage    string `json:"commit_message,omitempty"`
	KeepChild        bool   `json:"keep_child,omitempty"`
	RepoRootOverride string `json:"repo_root_override,omitempty"`
}

// MergeBackResult captures the full outcome of a child -> integration merge-back.
type MergeBackResult struct {
	Decision        domain.ChildMergeBackDecision   `json:"decision"`
	CleanupDecision domain.ChildAutoCleanupDecision `json:"cleanup_decision,omitempty"`
	Merged          bool                            `json:"merged"`
	AlreadyUpToDate bool                            `json:"already_up_to_date,omitempty"`
	Conflict        bool                            `json:"conflict,omitempty"`
	NewHeadSHA      string                          `json:"new_head_sha,omitempty"`
	ConflictFiles   []string                        `json:"conflict_files,omitempty"`
	ConflictMessage string                          `json:"conflict_message,omitempty"`
	ChildCleanedUp  bool                            `json:"child_cleaned_up,omitempty"`
	ParentWorktree  projectstate.WorktreeCache      `json:"parent_worktree"`
	ChildWorktree   *projectstate.WorktreeCache     `json:"child_worktree,omitempty"`
}

// DeleteWorktreeRequest deletes a worktree with dirty/unpushed safety checks.
type DeleteWorktreeRequest struct {
	ProjectID        string `json:"project_id"`
	WorktreeID       string `json:"worktree_id"`
	HumanConfirmed   bool   `json:"human_confirmed,omitempty"`
	DeleteBranch     bool   `json:"delete_branch,omitempty"`
	RepoRootOverride string `json:"repo_root_override,omitempty"`
	// OnlyIfSaved deletes the folder only when its branch, which stays, has all of
	// the work. It never forces Git.
	OnlyIfSaved bool `json:"-"`
}

// DeleteWorktreeResult reports the deletion decision and cleaned up counts.
type DeleteWorktreeResult struct {
	Decision                  domain.WorktreeDeletionDecision `json:"decision"`
	Deleted                   bool                            `json:"deleted"`
	DetachedPRs               int64                           `json:"detached_prs,omitempty"`
	Dirty                     bool                            `json:"dirty,omitempty"`
	UnpushedCommits           int                             `json:"unpushed_commits,omitempty"`
	UnmergedIntoParentCommits int                             `json:"unmerged_into_parent_commits,omitempty"`
}

// ReconcileReport summarizes daemon startup/on-demand worktree reconciliation.
type ReconcileReport struct {
	ProjectID string   `json:"project_id"`
	Checked   int      `json:"checked"`
	Available int      `json:"available"`
	Missing   int      `json:"missing"`
	Conflict  int      `json:"conflict"`
	Updated   []string `json:"updated,omitempty"`
}

// ListThreadWorktrees returns all worktrees for a project (or filtered to one
// thread when threadID != "") combined with CON-8 metadata.
func (s *Service) ListThreadWorktrees(ctx context.Context, projectID, threadID string) ([]domain.WorktreeView, error) {
	if s.worktrees == nil {
		return nil, fmt.Errorf("%w: worktree cache store is not configured", domain.ErrInvalidRequest)
	}
	wts, err := s.worktrees.ListWorktrees(ctx, strings.TrimSpace(projectID), strings.TrimSpace(threadID))
	if err != nil {
		return nil, err
	}
	metaByID := make(map[string]domain.WorktreeMetadata)
	if s.store != nil {
		metas, merr := s.store.ListWorktreeMetadata(ctx, strings.TrimSpace(projectID))
		if merr != nil {
			return nil, merr
		}
		for _, m := range metas {
			metaByID[m.WorktreeID] = m
		}
	}
	views := make([]domain.WorktreeView, 0, len(wts))
	for _, wt := range wts {
		v := domain.WorktreeView{Worktree: wt}
		if m, ok := metaByID[wt.ID]; ok {
			cp := m
			v.Metadata = &cp
		}
		views = append(views, v)
	}
	return views, nil
}

// EnsureIntegrationWorktree idempotently provisions the single main integration
// worktree and branch for a thread.
func (s *Service) EnsureIntegrationWorktree(ctx context.Context, req EnsureIntegrationWorktreeRequest) (domain.WorktreeView, error) {
	if s.store == nil || s.worktrees == nil {
		return domain.WorktreeView{}, fmt.Errorf("%w: thread and worktree stores are required", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	th, err := s.store.GetThread(ctx, pid, tid)
	if err != nil {
		return domain.WorktreeView{}, err
	}

	if th.IntegrationWorktreeID != "" {
		existing, gerr := s.worktrees.GetWorktree(ctx, pid, th.IntegrationWorktreeID)
		if gerr == nil && existing.Availability == projectstate.WorktreeAvailable {
			meta, ok, _ := s.store.GetWorktreeMetadata(ctx, pid, existing.ID)
			var metaPtr *domain.WorktreeMetadata
			if ok {
				metaPtr = &meta
			}
			return domain.WorktreeView{Worktree: existing, Metadata: metaPtr}, nil
		}
	}

	repoRoot, err := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	repoInfo, err := s.git.InspectRepo(ctx, repoRoot)
	if err != nil {
		return domain.WorktreeView{}, err
	}

	baseBranch := strings.TrimSpace(req.BaseBranch)
	if baseBranch == "" {
		baseBranch = strings.TrimSpace(th.BaseBranch)
	}
	if baseBranch == "" {
		baseBranch = repoInfo.DefaultBranch
	}

	branchName := domain.BuildBranchName(th.Slug, "")
	if branchName == "" {
		branchName = domain.BuildBranchName(th.ID, "")
	}
	wtSlug := th.Slug
	if wtSlug == "" {
		wtSlug = domain.NormalizeSlug(th.ID)
	}
	rawPath, err := worktreeinfra.BuildWorktreePath(s.dataDir, pid, repoInfo.CanonicalRoot, wtSlug, s.policyForProject(pid))
	if err != nil {
		return domain.WorktreeView{}, err
	}

	obs, err := s.git.CreateWorktree(ctx, domain.CreateWorktreeSpec{
		RepoRoot:   repoInfo.CanonicalRoot,
		TargetPath: rawPath,
		BranchName: branchName,
		StartPoint: baseBranch,
	})
	if err != nil {
		return domain.WorktreeView{}, err
	}

	wtID, err := s.newID("wt")
	if err != nil {
		return domain.WorktreeView{}, err
	}
	now := s.now()
	storedWT, err := s.worktrees.UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID:            wtID,
		ProjectID:     pid,
		ThreadID:      th.ID,
		Role:          projectstate.WorktreeIntegration,
		CanonicalPath: obs.ResolvedCanonicalPath,
		BranchName:    obs.BranchName,
		BaseBranch:    baseBranch,
		HeadCommitSHA: obs.HeadCommitSHA,
		Dirty:         obs.Dirty,
		Availability:  projectstate.WorktreeAvailable,
		SyncedAt:      now,
	}, 0)
	if err != nil {
		return domain.WorktreeView{}, err
	}

	meta, err := s.store.UpsertWorktreeMetadata(ctx, domain.WorktreeMetadata{
		WorktreeID: storedWT.ID,
		ProjectID:  pid,
		UpdatedAt:  now,
	})
	if err != nil {
		return domain.WorktreeView{}, err
	}

	th.IntegrationWorktreeID = storedWT.ID
	if th.BaseBranch == "" {
		th.BaseBranch = baseBranch
	}
	th.UpdatedAt = now
	if _, uerr := s.store.UpdateThread(ctx, th, th.Version); uerr != nil {
		return domain.WorktreeView{}, uerr
	}

	view := domain.WorktreeView{Worktree: storedWT, Metadata: &meta}
	s.emit(EventWorktreeCreated, view)
	return view, nil
}

// CreateChildWorktree creates an isolated child worktree branched from the
// current HEAD of the thread's integration worktree.
func (s *Service) CreateChildWorktree(ctx context.Context, req CreateChildWorktreeRequest) (domain.WorktreeView, error) {
	if s.store == nil || s.worktrees == nil {
		return domain.WorktreeView{}, fmt.Errorf("%w: thread and worktree stores are required", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	th, err := s.store.GetThread(ctx, pid, tid)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	if th.IntegrationWorktreeID == "" {
		return domain.WorktreeView{}, fmt.Errorf("%w: thread %s has no integration worktree", domain.ErrWorktreeUnavailable, th.ID)
	}
	parent, err := s.worktrees.GetWorktree(ctx, pid, th.IntegrationWorktreeID)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	if parent.Availability != projectstate.WorktreeAvailable {
		return domain.WorktreeView{}, fmt.Errorf("%w: integration worktree %s is %s", domain.ErrWorktreeUnavailable, parent.ID, parent.Availability)
	}

	repoRoot, err := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	parentObs, err := s.git.InspectWorktree(ctx, repoRoot, parent.CanonicalPath)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	if !parentObs.DirectoryExists || !parentObs.IsValidGitWorktree {
		return domain.WorktreeView{}, fmt.Errorf("%w: integration worktree %s is missing or invalid on disk", domain.ErrWorktreeUnavailable, parent.ID)
	}

	wtID, err := s.newID("wt")
	if err != nil {
		return domain.WorktreeView{}, err
	}
	shortSuffix := wtID
	if idx := strings.LastIndex(shortSuffix, "_"); idx >= 0 && len(shortSuffix)-idx-1 > 6 {
		shortSuffix = shortSuffix[idx+1 : idx+7]
	}

	childSlug := domain.NormalizeSlug(req.ChildSlug)
	if childSlug == "" {
		botPart := domain.NormalizeSlug(req.BotID)
		if botPart == "" {
			botPart = "worker"
		}
		childSlug = fmt.Sprintf("%s-%s", botPart, shortSuffix)
	}
	branchName := domain.BuildBranchName(th.Slug, childSlug)
	dirSlug := fmt.Sprintf("%s--%s", th.Slug, childSlug)

	rawPath, err := worktreeinfra.BuildWorktreePath(s.dataDir, pid, repoRoot, dirSlug, s.policyForProject(pid))
	if err != nil {
		return domain.WorktreeView{}, err
	}

	startPoint := parentObs.HeadCommitSHA
	if startPoint == "" {
		startPoint = parent.BranchName
	}
	obs, err := s.git.CreateWorktree(ctx, domain.CreateWorktreeSpec{
		RepoRoot:   repoRoot,
		TargetPath: rawPath,
		BranchName: branchName,
		StartPoint: startPoint,
	})
	if err != nil {
		return domain.WorktreeView{}, err
	}

	now := s.now()
	storedWT, err := s.worktrees.UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID:               wtID,
		ProjectID:        pid,
		ThreadID:         th.ID,
		ParentWorktreeID: parent.ID,
		Role:             projectstate.WorktreeChild,
		CanonicalPath:    obs.ResolvedCanonicalPath,
		BranchName:       obs.BranchName,
		BaseBranch:       parent.BranchName,
		HeadCommitSHA:    obs.HeadCommitSHA,
		Dirty:            obs.Dirty,
		Availability:     projectstate.WorktreeAvailable,
		SyncedAt:         now,
	}, 0)
	if err != nil {
		return domain.WorktreeView{}, err
	}
	meta, err := s.store.UpsertWorktreeMetadata(ctx, domain.WorktreeMetadata{
		WorktreeID: storedWT.ID,
		ProjectID:  pid,
		OwnerBotID: strings.TrimSpace(req.BotID),
		UpdatedAt:  now,
	})
	if err != nil {
		return domain.WorktreeView{}, err
	}

	view := domain.WorktreeView{Worktree: storedWT, Metadata: &meta}
	s.emit(EventWorktreeCreated, view)
	return view, nil
}

// AllocateWorktreeForBot evaluates DecideWorktreeAllocation atomically against
// active writer reservations, provisions an integration or child worktree when
// required, runs DecideWorktreeFencing before returning, and yields a release
// callback that frees the writer/session slot when the turn finishes.
func (s *Service) AllocateWorktreeForBot(ctx context.Context, req AllocateWorktreeRequest) (WorktreeAllocationLease, error) {
	if s.store == nil || s.worktrees == nil {
		return WorktreeAllocationLease{}, fmt.Errorf("%w: thread and worktree stores are required", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	botID := strings.TrimSpace(req.BotID)

	th, err := s.store.GetThread(ctx, pid, tid)
	if err != nil {
		return WorktreeAllocationLease{}, err
	}

	views, err := s.ListThreadWorktrees(ctx, pid, tid)
	if err != nil {
		return WorktreeAllocationLease{}, err
	}

	var integrationWT *projectstate.WorktreeCache
	var existingChildWT *projectstate.WorktreeCache
	for i := range views {
		wt := views[i].Worktree
		if wt.ID == th.IntegrationWorktreeID || wt.Role == projectstate.WorktreeIntegration {
			cp := wt
			integrationWT = &cp
		}
		if wt.Role == projectstate.WorktreeChild && views[i].Metadata != nil && views[i].Metadata.OwnerBotID == botID {
			if existingChildWT == nil || wt.Availability == projectstate.WorktreeConflict ||
				(existingChildWT.Availability != projectstate.WorktreeConflict && wt.Availability == projectstate.WorktreeAvailable) {
				cp := wt
				existingChildWT = &cp
			}
		}
	}

	// Gather live Git state outside s.mu so allocation never trusts stale
	// WorktreeCache.Dirty flags or blocks on missing child directories.
	var (
		integrationDirty     bool
		existingChildHasWork bool
	)
	if s.git != nil {
		repoRoot, _ := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
		if integrationWT != nil && integrationWT.Availability == projectstate.WorktreeAvailable {
			if intObs, ierr := s.git.InspectWorktree(ctx, repoRoot, integrationWT.CanonicalPath); ierr == nil && intObs.DirectoryExists && intObs.IsValidGitWorktree {
				integrationDirty = intObs.Dirty
			}
		}
		if existingChildWT != nil && existingChildWT.Availability == projectstate.WorktreeAvailable {
			childObs, cerr := s.git.InspectWorktree(ctx, repoRoot, existingChildWT.CanonicalPath)
			if cerr != nil {
				// Fail safe: treat uninspectable child as having work so we never strand it.
				existingChildHasWork = true
			} else if !childObs.DirectoryExists || !childObs.IsValidGitWorktree {
				// Reconcile missing child before deciding so we don't waste a turn fencing it.
				missing := *existingChildWT
				missing.Availability = projectstate.WorktreeMissing
				missing.Dirty = false
				missing.SyncedAt = s.now()
				if updated, uerr := s.worktrees.UpsertWorktree(ctx, missing, missing.Version); uerr == nil {
					s.emit(EventWorktreeUpdated, updated)
				}
				existingChildWT = nil
			} else {
				existingChildHasWork = childObs.Dirty
				if !existingChildHasWork && integrationWT != nil && integrationWT.BranchName != "" && existingChildWT.BranchName != "" {
					ahead, aerr := s.git.CommitsAhead(ctx, integrationWT.CanonicalPath, integrationWT.BranchName, existingChildWT.BranchName)
					if aerr != nil || ahead > 0 {
						existingChildHasWork = true
					}
				}
			}
		}
	}

	tKey := threadKey(pid, tid)
	var decision domain.WorktreeAllocationDecision
	var reservedIntWriter bool
	var reservedWTID string

	err = lockscope.WithMutexLock(&s.mu, func() error {
		facts := rules.WorktreeAllocationFacts{
			ThreadKind:                   th.Kind,
			ThreadStatus:                 th.Status,
			BotID:                        botID,
			BotRole:                      req.BotRole,
			WorkspaceWritable:            req.WorkspaceWritable,
			ActiveIntegrationWriterBotID: s.activeIntegrationWriter[tKey],
			ExistingChildHasWork:         existingChildHasWork,
			IntegrationDirty:             integrationDirty,
			ParallelWriterCount:          req.ParallelWriterCount,
			ForceIsolatedChild:           req.ForceIsolatedChild,
		}
		if integrationWT != nil {
			facts.IntegrationWorktreeID = integrationWT.ID
			facts.IntegrationAvailability = integrationWT.Availability
		}
		if existingChildWT != nil {
			facts.ExistingChildWorktreeID = existingChildWT.ID
			facts.ExistingChildAvailability = existingChildWT.Availability
		}
		decision = rules.DecideWorktreeAllocation(facts)
		switch decision.Kind {
		case rules.AllocationIntegrationWriter:
			s.activeIntegrationWriter[tKey] = botID
			s.activeWorktreeSessions[decision.TargetWorktreeID]++
			reservedIntWriter = true
			reservedWTID = decision.TargetWorktreeID
		case rules.AllocationIntegrationReadOnly, rules.AllocationReuseChildWriter:
			s.activeWorktreeSessions[decision.TargetWorktreeID]++
			reservedWTID = decision.TargetWorktreeID
		}
		return nil
	})
	if err != nil {
		return WorktreeAllocationLease{}, err
	}

	releaseReservation := func() {
		if reservedWTID == "" && !reservedIntWriter {
			return
		}
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if reservedIntWriter && s.activeIntegrationWriter[tKey] == botID {
				delete(s.activeIntegrationWriter, tKey)
			}
			if reservedWTID != "" {
				if s.activeWorktreeSessions[reservedWTID] <= 1 {
					delete(s.activeWorktreeSessions, reservedWTID)
				} else {
					s.activeWorktreeSessions[reservedWTID]--
				}
			}
			return nil
		})
	}

	switch decision.Kind {
	case rules.AllocationBlocked:
		return WorktreeAllocationLease{Decision: decision}, fmt.Errorf("%w: %s", domain.ErrWorktreeAllocationBlocked, decision.Reason)

	case rules.AllocationReadOnlyRepoRoot:
		repoRoot, rerr := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
		if rerr != nil {
			return WorktreeAllocationLease{Decision: decision}, rerr
		}
		return WorktreeAllocationLease{
			Decision:      decision,
			CanonicalPath: repoRoot,
			Release:       func() {},
		}, nil

	case rules.AllocationProvisionIntegrationThenWrite:
		if _, perr := s.EnsureIntegrationWorktree(ctx, EnsureIntegrationWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         tid,
			RepoRootOverride: req.RepoRootOverride,
		}); perr != nil {
			if errors.Is(perr, domain.ErrNotGitRepository) || errors.Is(perr, domain.ErrRepositoryHasNoCommits) {
				return s.allocateProjectFolder(ctx, pid, req.RepoRootOverride, perr)
			}
			return WorktreeAllocationLease{Decision: decision}, perr
		}
		// Re-run allocation now that the integration worktree exists so writer
		// reservations and parallel child rules apply uniformly.
		return s.AllocateWorktreeForBot(ctx, req)

	case rules.AllocationCreateChildWriter:
		childView, cerr := s.CreateChildWorktree(ctx, CreateChildWorktreeRequest{
			ProjectID:        pid,
			ThreadID:         tid,
			BotID:            botID,
			RepoRootOverride: req.RepoRootOverride,
		})
		if cerr != nil {
			return WorktreeAllocationLease{Decision: decision}, cerr
		}
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.activeWorktreeSessions[childView.Worktree.ID]++
			reservedWTID = childView.Worktree.ID
			return nil
		})
		decision.TargetWorktreeID = childView.Worktree.ID
		return s.finalizeFencedLease(ctx, pid, tid, botID, childView.Worktree.ID, req.RepoRootOverride, decision, releaseReservation)

	case rules.AllocationIntegrationReadOnly, rules.AllocationIntegrationWriter, rules.AllocationReuseChildWriter:
		return s.finalizeFencedLease(ctx, pid, tid, botID, decision.TargetWorktreeID, req.RepoRootOverride, decision, releaseReservation)

	default:
		releaseReservation()
		return WorktreeAllocationLease{Decision: decision}, fmt.Errorf("%w: unexpected allocation decision %s", domain.ErrWorktreeAllocationBlocked, decision.Kind)
	}
}

// allocateProjectFolder lets a bot work in a project that has no git history. It
// is checked on every turn, so worktrees start with the first commit.
func (s *Service) allocateProjectFolder(ctx context.Context, projectID, repoOverride string, reason error) (WorktreeAllocationLease, error) {
	decision := domain.WorktreeAllocationDecision{
		Kind:   rules.AllocationProjectFolderWriter,
		Reason: reason.Error(),
	}
	root, err := s.resolveProjectRepoRoot(ctx, projectID, repoOverride)
	if err != nil {
		return WorktreeAllocationLease{Decision: decision}, err
	}
	return WorktreeAllocationLease{
		Decision:      decision,
		CanonicalPath: root,
		Release:       func() {},
	}, nil
}

func (s *Service) finalizeFencedLease(
	ctx context.Context,
	projectID, threadID, botID, worktreeID, repoOverride string,
	decision domain.WorktreeAllocationDecision,
	release func(),
) (WorktreeAllocationLease, error) {
	fenceDec, wt, ferr := s.FenceWorktree(ctx, FenceWorktreeRequest{
		ProjectID:        projectID,
		ThreadID:         threadID,
		WorktreeID:       worktreeID,
		RepoRootOverride: repoOverride,
	})
	if ferr != nil {
		release()
		return WorktreeAllocationLease{Decision: decision}, fmt.Errorf("%w (%s): %w", domain.ErrWorktreeFencingFailed, fenceDec.Kind, ferr)
	}
	isWriterLease := decision.Kind == rules.AllocationIntegrationWriter ||
		decision.Kind == rules.AllocationCreateChildWriter ||
		decision.Kind == rules.AllocationReuseChildWriter
	var once sync.Once
	return WorktreeAllocationLease{
		Decision:      decision,
		WorktreeID:    wt.ID,
		CanonicalPath: wt.CanonicalPath,
		BranchName:    wt.BranchName,
		HeadCommitSHA: wt.HeadCommitSHA,
		Role:          wt.Role,
		Dirty:         wt.Dirty,
		Release: func() {
			once.Do(func() {
				release()
				if isWriterLease {
					s.onWriterLeaseReleased(projectID, threadID, botID, wt, repoOverride)
				}
			})
		},
	}, nil
}

// onWriterLeaseReleased refreshes live Dirty/HeadCommitSHA in WorktreeCache
// using a non-cancelled bounded context (so /stop never aborts cleanup), and
// for child worktrees automatically merges back clean committed work into
// integration (or posts a thread notice when uncommitted edits remain).
func (s *Service) onWriterLeaseReleased(projectID, threadID, botID string, wt projectstate.WorktreeCache, repoOverride string) {
	if s.git == nil || s.worktrees == nil {
		return
	}
	syncCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// The bot's turn is over, so nobody sees an error from here.
	leftAlone := func(why string, err error) {
		slog.Warn("the work of a bot was not merged back", "worktree", wt.ID, "why", why, "error", err)
	}
	repoRoot, rerr := s.resolveProjectRepoRoot(syncCtx, projectID, repoOverride)
	if rerr != nil {
		leftAlone("the project was not found", rerr)
		return
	}
	current, gerr := s.worktrees.GetWorktree(syncCtx, projectID, wt.ID)
	if gerr != nil {
		leftAlone("the worktree is unknown", gerr)
		return
	}
	obs, oerr := s.git.InspectWorktree(syncCtx, repoRoot, current.CanonicalPath)
	if oerr != nil {
		leftAlone("git could not read the worktree", oerr)
		return
	}

	nextAvail := current.Availability
	if !obs.DirectoryExists || !obs.IsValidGitWorktree {
		nextAvail = projectstate.WorktreeMissing
	}
	changed := current.Dirty != obs.Dirty ||
		(obs.HeadCommitSHA != "" && current.HeadCommitSHA != obs.HeadCommitSHA) ||
		current.Availability != nextAvail
	if changed {
		current.Dirty = obs.Dirty
		if obs.HeadCommitSHA != "" {
			current.HeadCommitSHA = obs.HeadCommitSHA
		}
		current.Availability = nextAvail
		current.SyncedAt = s.now()
		if updated, uerr := s.worktrees.UpsertWorktree(syncCtx, current, current.Version); uerr == nil {
			current = updated
			s.emit(EventWorktreeUpdated, updated)
		} else {
			slog.Warn("the state of a worktree was not saved", "worktree", wt.ID, "error", uerr)
		}
	}

	if current.Role == projectstate.WorktreeChild && current.Availability != projectstate.WorktreeAvailable {
		leftAlone("the worktree is "+string(current.Availability), nil)
	}
	if current.Role != projectstate.WorktreeChild || current.Availability != projectstate.WorktreeAvailable || current.ParentWorktreeID == "" {
		return
	}
	childActive, _ := s.activeSessionFlags(current.ID, current.ParentWorktreeID)
	if childActive {
		return
	}

	if obs.Dirty {
		if threadID != "" {
			s.notifyThread(syncCtx, projectID, threadID, fmt.Sprintf(
				"@%s left uncommitted changes in child worktree %s (%s). Future turns for @%s will stay in this child worktree until changes are committed and merged back into the integration branch.",
				botID, current.CanonicalPath, current.BranchName, botID,
			))
		}
		return
	}

	parent, perr := s.worktrees.GetWorktree(syncCtx, projectID, current.ParentWorktreeID)
	if perr != nil || parent.Availability != projectstate.WorktreeAvailable {
		return
	}
	ahead, aerr := s.git.CommitsAhead(syncCtx, parent.CanonicalPath, parent.BranchName, current.BranchName)
	if aerr != nil {
		leftAlone("git could not count the commits", aerr)
	}
	if aerr != nil || ahead <= 0 {
		return
	}

	res, merr := s.MergeBackChildWorktree(syncCtx, MergeBackRequest{
		ProjectID:        projectID,
		ChildWorktreeID:  current.ID,
		RepoRootOverride: repoOverride,
	})
	if merr != nil {
		if !errors.Is(merr, domain.ErrMergeBackConflict) && threadID != "" {
			s.notifyThread(syncCtx, projectID, threadID, fmt.Sprintf(
				"Auto merge-back for @%s child worktree %s (%s) could not run yet: %s.",
				botID, current.CanonicalPath, current.BranchName, merr.Error(),
			))
		}
		return
	}
	if res.Merged && !res.AlreadyUpToDate && threadID != "" {
		s.notifyThread(syncCtx, projectID, threadID, fmt.Sprintf(
			"Merged @%s child branch %s (%d commit(s)) into integration branch %s.",
			botID, current.BranchName, ahead, parent.BranchName,
		))
	}
}

// FenceWorktree verifies canonical path identity (macOS /var aliases), git
// toplevel, checked-out branch, scope ownership, and availability before
// launching any harness session.
func (s *Service) FenceWorktree(ctx context.Context, req FenceWorktreeRequest) (domain.WorktreeFencingDecision, projectstate.WorktreeCache, error) {
	if s.worktrees == nil {
		return domain.WorktreeFencingDecision{}, projectstate.WorktreeCache{}, fmt.Errorf("%w: worktree store not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	wtID := strings.TrimSpace(req.WorktreeID)
	wt, err := s.worktrees.GetWorktree(ctx, pid, wtID)
	if err != nil {
		return domain.WorktreeFencingDecision{}, projectstate.WorktreeCache{}, err
	}

	repoRoot, _ := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
	obs, err := s.git.InspectWorktree(ctx, repoRoot, wt.CanonicalPath)
	if err != nil {
		return domain.WorktreeFencingDecision{}, wt, err
	}

	dec := rules.DecideWorktreeFencing(rules.WorktreeFencingFacts{
		ExpectedProjectID:        pid,
		ActualProjectID:          wt.ProjectID,
		ExpectedThreadID:         strings.TrimSpace(req.ThreadID),
		ActualThreadID:           wt.ThreadID,
		ExpectedWorktreeID:       wtID,
		ActualWorktreeID:         wt.ID,
		ExpectedCanonicalPath:    wt.CanonicalPath,
		ResolvedCanonicalPath:    obs.ResolvedCanonicalPath,
		GitToplevelCanonicalPath: obs.GitToplevelCanonicalPath,
		ExpectedBranch:           wt.BranchName,
		ActualBranch:             obs.BranchName,
		DirectoryExists:          obs.DirectoryExists,
		IsValidGitWorktree:       obs.IsValidGitWorktree,
		Availability:             wt.Availability,
	})

	if dec.Kind == rules.FenceMissing && wt.Availability == projectstate.WorktreeAvailable {
		wt.Availability = projectstate.WorktreeMissing
		wt.Dirty = false
		wt.SyncedAt = s.now()
		if updated, uerr := s.worktrees.UpsertWorktree(ctx, wt, wt.Version); uerr == nil {
			wt = updated
			s.emit(EventWorktreeUpdated, wt)
		}
	}

	if dec.Kind != rules.FenceAllowed {
		return dec, wt, fmt.Errorf("%w: %s", domain.ErrWorktreeFencingFailed, dec.Reason)
	}

	// Keep HeadCommitSHA and Dirty fresh on the returned worktree copy.
	if obs.HeadCommitSHA != "" {
		wt.HeadCommitSHA = obs.HeadCommitSHA
	}
	wt.Dirty = obs.Dirty
	return dec, wt, nil
}

// MergeBackChildWorktree safely merges a child worktree's branch back into its
// parent integration worktree. Conflicts preserve both states untouched, mark
// the child worktree as `conflict`, and notify the thread. Clean merges
// automatically remove the child worktree unless KeepChild is true or the
// child is dirty / has remaining unmerged commits.
func (s *Service) MergeBackChildWorktree(ctx context.Context, req MergeBackRequest) (MergeBackResult, error) {
	if s.worktrees == nil || s.store == nil {
		return MergeBackResult{}, fmt.Errorf("%w: thread and worktree stores are required", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	childID := strings.TrimSpace(req.ChildWorktreeID)
	child, err := s.worktrees.GetWorktree(ctx, pid, childID)
	if err != nil {
		return MergeBackResult{}, err
	}
	if child.ParentWorktreeID == "" {
		dec := rules.DecideChildMergeBack(rules.ChildMergeBackFacts{
			ChildWorktreeID: child.ID,
			ChildRole:       child.Role,
		})
		return MergeBackResult{Decision: dec}, fmt.Errorf("%w: %s", domain.ErrMergeBackBlocked, dec.Reason)
	}

	// Serialize merges targeting the same integration worktree without holding
	// a Go mutex across Git I/O.
	releaseMerge, err := s.acquireMergeSlot(ctx, child.ParentWorktreeID)
	if err != nil {
		return MergeBackResult{}, err
	}
	defer releaseMerge()

	// Re-read fresh state after acquiring serialization slot.
	child, err = s.worktrees.GetWorktree(ctx, pid, childID)
	if err != nil {
		return MergeBackResult{}, err
	}
	parent, err := s.worktrees.GetWorktree(ctx, pid, child.ParentWorktreeID)
	if err != nil {
		return MergeBackResult{}, err
	}

	repoRoot, err := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)
	if err != nil {
		return MergeBackResult{}, err
	}

	childObs, err := s.git.InspectWorktree(ctx, repoRoot, child.CanonicalPath)
	if err != nil {
		return MergeBackResult{}, err
	}
	parentObs, err := s.git.InspectWorktree(ctx, repoRoot, parent.CanonicalPath)
	if err != nil {
		return MergeBackResult{}, err
	}

	childAvail := child.Availability
	if !childObs.DirectoryExists || !childObs.IsValidGitWorktree {
		childAvail = projectstate.WorktreeMissing
	}
	parentAvail := parent.Availability
	if !parentObs.DirectoryExists || !parentObs.IsValidGitWorktree {
		parentAvail = projectstate.WorktreeMissing
	}

	commitsAhead := 0
	if childAvail == projectstate.WorktreeAvailable && parentAvail == projectstate.WorktreeAvailable {
		commitsAhead, err = s.git.CommitsAhead(ctx, parent.CanonicalPath, parent.BranchName, child.BranchName)
		if err != nil {
			return MergeBackResult{}, err
		}
	}

	childActive, parentActive := s.activeSessionFlags(child.ID, parent.ID)
	dec := rules.DecideChildMergeBack(rules.ChildMergeBackFacts{
		ChildWorktreeID:     child.ID,
		ParentWorktreeID:    parent.ID,
		ChildRole:           child.Role,
		ParentRole:          parent.Role,
		ChildAvailability:   childAvail,
		ParentAvailability:  parentAvail,
		ChildBranch:         child.BranchName,
		ParentBranch:        parent.BranchName,
		ChildDirty:          childObs.Dirty,
		ParentDirty:         parentObs.Dirty,
		CommitsAhead:        commitsAhead,
		ChildActiveSession:  childActive,
		ParentActiveSession: parentActive,
	})

	switch dec.Kind {
	case rules.MergeBackAlreadyUpToDate:
		res := MergeBackResult{
			Decision:        dec,
			Merged:          true,
			AlreadyUpToDate: true,
			NewHeadSHA:      parentObs.HeadCommitSHA,
			ParentWorktree:  parent,
			ChildWorktree:   &child,
		}
		res.CleanupDecision, res.ChildCleanedUp = s.maybeAutoCleanupChild(ctx, repoRoot, pid, parent, child, req.KeepChild)
		if res.ChildCleanedUp {
			res.ChildWorktree = nil
		}
		return res, nil

	case rules.MergeBackProceed:
		// Continue to Git merge below.
	default:
		return MergeBackResult{
			Decision:       dec,
			ParentWorktree: parent,
			ChildWorktree:  &child,
		}, fmt.Errorf("%w: %s", domain.ErrMergeBackBlocked, dec.Reason)
	}

	mergeRes, err := s.git.MergeBranch(ctx, parent.CanonicalPath, child.BranchName, req.CommitMessage)
	if err != nil {
		return MergeBackResult{Decision: dec, ParentWorktree: parent, ChildWorktree: &child}, err
	}

	now := s.now()
	if mergeRes.Conflict {
		// Preserve both worktrees intact: mark child worktree as conflict and notify thread.
		child.Availability = projectstate.WorktreeConflict
		child.HeadCommitSHA = childObs.HeadCommitSHA
		child.Dirty = childObs.Dirty
		child.SyncedAt = now
		if updatedChild, uerr := s.worktrees.UpsertWorktree(ctx, child, child.Version); uerr == nil {
			child = updatedChild
		}
		existingMeta, _, _ := s.store.GetWorktreeMetadata(ctx, pid, child.ID)
		existingMeta.WorktreeID = child.ID
		existingMeta.ProjectID = pid
		existingMeta.ConflictFiles = mergeRes.ConflictFiles
		existingMeta.ConflictMessage = truncateBytes(mergeRes.Message, domain.MaxConflictMessageBytes)
		existingMeta.UpdatedAt = now
		_, _ = s.store.UpsertWorktreeMetadata(ctx, existingMeta)

		filesSummary := strings.Join(mergeRes.ConflictFiles, ", ")
		if filesSummary == "" {
			filesSummary = "(see git merge output)"
		}
		notice := fmt.Sprintf(
			"Merge-back conflict between child branch %s (%s) and integration branch %s (%s). Both worktrees were preserved intact. Conflicting files: %s.",
			child.BranchName, child.ID, parent.BranchName, parent.ID, filesSummary,
		)
		if child.ThreadID != "" {
			s.notifyThread(ctx, pid, child.ThreadID, notice)
		}
		res := MergeBackResult{
			Decision:        dec,
			Merged:          false,
			Conflict:        true,
			ConflictFiles:   mergeRes.ConflictFiles,
			ConflictMessage: existingMeta.ConflictMessage,
			ParentWorktree:  parent,
			ChildWorktree:   &child,
		}
		s.emit(EventWorktreeConflict, map[string]any{
			"project_id":       pid,
			"thread_id":        child.ThreadID,
			"child_worktree":   child,
			"parent_worktree":  parent,
			"conflict_files":   mergeRes.ConflictFiles,
			"conflict_message": existingMeta.ConflictMessage,
		})
		return res, fmt.Errorf("%w: %s", domain.ErrMergeBackConflict, filesSummary)
	}

	// Clean merge succeeded!
	parent.HeadCommitSHA = mergeRes.NewHeadSHA
	parent.Dirty = false
	parent.Availability = projectstate.WorktreeAvailable
	parent.SyncedAt = now
	if updatedParent, uerr := s.worktrees.UpsertWorktree(ctx, parent, parent.Version); uerr == nil {
		parent = updatedParent
	}

	existingMeta, _, _ := s.store.GetWorktreeMetadata(ctx, pid, child.ID)
	existingMeta.WorktreeID = child.ID
	existingMeta.ProjectID = pid
	existingMeta.ConflictFiles = nil
	existingMeta.ConflictMessage = ""
	existingMeta.MergedIntoSHA = mergeRes.NewHeadSHA
	existingMeta.MergedAt = &now
	existingMeta.UpdatedAt = now
	_, _ = s.store.UpsertWorktreeMetadata(ctx, existingMeta)

	cleanupDec, cleanedUp := s.maybeAutoCleanupChild(ctx, repoRoot, pid, parent, child, req.KeepChild)

	res := MergeBackResult{
		Decision:        dec,
		CleanupDecision: cleanupDec,
		Merged:          true,
		NewHeadSHA:      mergeRes.NewHeadSHA,
		ChildCleanedUp:  cleanedUp,
		ParentWorktree:  parent,
	}
	if !cleanedUp {
		res.ChildWorktree = &child
	}
	s.emit(EventWorktreeMerged, res)
	return res, nil
}

func (s *Service) maybeAutoCleanupChild(
	ctx context.Context,
	repoRoot, projectID string,
	parent, child projectstate.WorktreeCache,
	keepChild bool,
) (domain.ChildAutoCleanupDecision, bool) {
	obs, err := s.git.InspectWorktree(ctx, repoRoot, child.CanonicalPath)
	childDirty := err != nil || obs.Dirty
	unmerged := 0
	if err == nil && obs.IsValidGitWorktree {
		if ahead, aerr := s.git.CommitsAhead(ctx, parent.CanonicalPath, parent.BranchName, child.BranchName); aerr == nil {
			unmerged = ahead
		} else {
			unmerged = 1 // fail safe: do not auto-delete if commit count cannot be verified
		}
	}
	childActive, _ := s.activeSessionFlags(child.ID, "")
	dec := rules.DecideChildAutoCleanup(rules.ChildAutoCleanupFacts{
		MergeSucceeded:            true,
		KeepChild:                 keepChild,
		ChildDirty:                childDirty,
		UnmergedCommitsAfterMerge: unmerged,
		ChildActiveSession:        childActive,
	})
	if dec.Kind != rules.ChildCleanupRemove {
		return dec, false
	}
	if rerr := s.git.RemoveWorktree(ctx, repoRoot, child.CanonicalPath, false); rerr != nil {
		return domain.ChildAutoCleanupDecision{Kind: rules.ChildCleanupBlocked, Reason: rerr.Error()}, false
	}
	_ = s.git.DeleteBranch(ctx, repoRoot, child.BranchName, false)
	_, _ = s.worktrees.DeleteWorktree(ctx, projectID, child.ID)
	_ = s.store.DeleteWorktreeMetadata(ctx, projectID, child.ID)
	return dec, true
}

// DeleteWorktree protects dirty worktrees and unpushed/unmerged commits behind
// DecideWorktreeDeletionSafety, requiring explicit human confirmation when at risk.
func (s *Service) DeleteWorktree(ctx context.Context, req DeleteWorktreeRequest) (DeleteWorktreeResult, error) {
	if s.worktrees == nil {
		return DeleteWorktreeResult{}, fmt.Errorf("%w: worktree store not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	wtID := strings.TrimSpace(req.WorktreeID)

	wt, err := s.worktrees.GetWorktree(ctx, pid, wtID)
	if err != nil {
		if errors.Is(err, projectstate.ErrNotFound) {
			dec := rules.DecideWorktreeDeletionSafety(rules.WorktreeDeletionFacts{
				WorktreeID: wtID,
				Found:      false,
			})
			return DeleteWorktreeResult{Decision: dec}, domain.ErrNotFound
		}
		return DeleteWorktreeResult{}, err
	}

	allWTs, err := s.worktrees.ListWorktrees(ctx, pid, "")
	if err != nil {
		return DeleteWorktreeResult{}, err
	}
	var childCount int64
	var parentWT *projectstate.WorktreeCache
	for i := range allWTs {
		if allWTs[i].ParentWorktreeID == wt.ID {
			childCount++
		}
		if wt.ParentWorktreeID != "" && allWTs[i].ID == wt.ParentWorktreeID {
			cp := allWTs[i]
			parentWT = &cp
		}
	}

	activeSessions := s.activeSessionCount(wt.ID)
	repoRoot, repoErr := s.resolveProjectRepoRoot(ctx, pid, req.RepoRootOverride)

	if repoErr != nil && req.OnlyIfSaved {
		return DeleteWorktreeResult{}, repoErr
	}

	var (
		isMissing      bool
		dirty          bool
		detached       bool
		unpushed       int
		unmergedParent int
	)
	if repoErr == nil {
		obs, ierr := s.git.InspectWorktree(ctx, repoRoot, wt.CanonicalPath)
		if ierr != nil {
			return DeleteWorktreeResult{}, ierr
		}
		isMissing = !obs.DirectoryExists
		dirty = obs.Dirty
		if !isMissing && obs.IsValidGitWorktree {
			detached = obs.BranchName == ""
			if obs.HasUpstream {
				unpushed = obs.UnpushedCommits
			} else if wt.Role != projectstate.WorktreeChild && wt.BaseBranch != "" {
				if ahead, aerr := s.git.CommitsAhead(ctx, wt.CanonicalPath, wt.BaseBranch, wt.BranchName); aerr == nil {
					unpushed = ahead
				}
			}
			if wt.Role == projectstate.WorktreeChild && parentWT != nil && parentWT.BranchName != "" {
				if ahead, aerr := s.git.CommitsAhead(ctx, wt.CanonicalPath, parentWT.BranchName, wt.BranchName); aerr == nil {
					unmergedParent = ahead
				}
			}
		}
	}

	dec := rules.DecideWorktreeDeletionSafety(rules.WorktreeDeletionFacts{
		WorktreeID:                wt.ID,
		Role:                      wt.Role,
		Found:                     true,
		ChildCount:                childCount,
		ActiveSessions:            activeSessions,
		IsMissingOnDisk:           isMissing,
		Dirty:                     dirty,
		UnpushedCommits:           unpushed,
		UnmergedIntoParentCommits: unmergedParent,
		HumanConfirmed:            req.HumanConfirmed && !req.OnlyIfSaved,
		BranchStays:               req.OnlyIfSaved && !req.DeleteBranch,
		DetachedHead:              detached,
	})

	res := DeleteWorktreeResult{
		Decision:                  dec,
		Dirty:                     dirty,
		UnpushedCommits:           unpushed,
		UnmergedIntoParentCommits: unmergedParent,
	}

	switch dec.Kind {
	case rules.DeletionRequiresHumanConfirmation:
		return res, fmt.Errorf("%w: %s", domain.ErrDeletionRequiresConfirm, dec.Reason)
	case rules.DeletionBlockedHasChildren, rules.DeletionBlockedActiveSession, rules.DeletionInvalidFacts:
		return res, fmt.Errorf("%w: %s", domain.ErrDeletionBlocked, dec.Reason)
	case rules.DeletionNotFound:
		return res, domain.ErrNotFound
	case rules.DeletionAllowedClean, rules.DeletionAllowedConfirmed:
		force := dec.Kind == rules.DeletionAllowedConfirmed
		if repoErr == nil {
			if rerr := s.git.RemoveWorktree(ctx, repoRoot, wt.CanonicalPath, force); rerr != nil {
				return res, rerr
			}
			if req.DeleteBranch && wt.BranchName != "" {
				_ = s.git.DeleteBranch(ctx, repoRoot, wt.BranchName, force)
			}
		}
		detachedPRs, derr := s.worktrees.DeleteWorktree(ctx, pid, wt.ID)
		if derr != nil {
			return res, derr
		}
		if s.store != nil {
			_ = s.store.DeleteWorktreeMetadata(ctx, pid, wt.ID)
			if wt.ThreadID != "" {
				if th, gerr := s.store.GetThread(ctx, pid, wt.ThreadID); gerr == nil && th.IntegrationWorktreeID == wt.ID {
					th.IntegrationWorktreeID = ""
					th.UpdatedAt = s.now()
					_, _ = s.store.UpdateThread(ctx, th, th.Version)
				}
			}
		}
		res.Deleted = true
		res.DetachedPRs = detachedPRs
		s.emit(EventWorktreeDeleted, map[string]any{
			"project_id":   pid,
			"thread_id":    wt.ThreadID,
			"worktree_id":  wt.ID,
			"branch_name":  wt.BranchName,
			"detached_prs": detachedPRs,
		})
		return res, nil
	default:
		return res, fmt.Errorf("%w: unexpected deletion decision %s", domain.ErrDeletionBlocked, dec.Kind)
	}
}

// ReconcileProjectWorktrees inspects every cached worktree for projectID on
// disk (e.g. after daemon restart or manual directory removal), refreshes
// HEAD SHA and dirty status, and transitions missing directories to
// `availability = missing` without failing startup.
func (s *Service) ReconcileProjectWorktrees(ctx context.Context, projectID, repoRootOverride string) (ReconcileReport, error) {
	if s.worktrees == nil {
		return ReconcileReport{}, fmt.Errorf("%w: worktree store not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(projectID)
	report := ReconcileReport{ProjectID: pid}

	wts, err := s.worktrees.ListWorktrees(ctx, pid, "")
	if err != nil {
		return report, err
	}
	repoRoot, repoErr := s.resolveProjectRepoRoot(ctx, pid, repoRootOverride)
	if repoErr == nil {
		_ = s.git.PruneWorktrees(ctx, repoRoot)
	}

	now := s.now()
	for _, wt := range wts {
		report.Checked++
		obs, ierr := s.git.InspectWorktree(ctx, repoRoot, wt.CanonicalPath)
		nextAvail := wt.Availability
		nextDirty := wt.Dirty
		nextHead := wt.HeadCommitSHA
		nextBranch := wt.BranchName

		if ierr != nil || !obs.DirectoryExists || !obs.IsValidGitWorktree {
			nextAvail = projectstate.WorktreeMissing
			nextDirty = false
		} else {
			nextDirty = obs.Dirty
			if obs.HeadCommitSHA != "" {
				nextHead = obs.HeadCommitSHA
			}
			if obs.BranchName != "" {
				nextBranch = obs.BranchName
			}
			// Preserve conflict marker if unresolved conflict metadata exists.
			keepConflict := false
			if wt.Availability == projectstate.WorktreeConflict && s.store != nil {
				if meta, ok, merr := s.store.GetWorktreeMetadata(ctx, pid, wt.ID); merr == nil && ok && len(meta.ConflictFiles) > 0 {
					keepConflict = true
				}
			}
			if keepConflict {
				nextAvail = projectstate.WorktreeConflict
			} else {
				nextAvail = projectstate.WorktreeAvailable
			}
		}

		switch nextAvail {
		case projectstate.WorktreeAvailable:
			report.Available++
		case projectstate.WorktreeMissing:
			report.Missing++
		case projectstate.WorktreeConflict:
			report.Conflict++
		}

		if nextAvail != wt.Availability || nextDirty != wt.Dirty || nextHead != wt.HeadCommitSHA || nextBranch != wt.BranchName {
			wt.Availability = nextAvail
			wt.Dirty = nextDirty
			wt.HeadCommitSHA = nextHead
			wt.BranchName = nextBranch
			wt.SyncedAt = now
			if _, uerr := s.worktrees.UpsertWorktree(ctx, wt, wt.Version); uerr == nil {
				report.Updated = append(report.Updated, wt.ID)
			}
		}
	}

	if len(report.Updated) > 0 {
		s.emit(EventWorktreeReconcile, report)
	}
	return report, nil
}

func (s *Service) activeSessionCount(worktreeID string) int {
	var count int
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		count = s.activeWorktreeSessions[worktreeID]
		return nil
	})
	return count
}

func (s *Service) activeSessionFlags(childID, parentID string) (childActive, parentActive bool) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		childActive = s.activeWorktreeSessions[childID] > 0
		if parentID != "" {
			parentActive = s.activeWorktreeSessions[parentID] > 0
		}
		return nil
	})
	return childActive, parentActive
}

func (s *Service) acquireMergeSlot(ctx context.Context, integrationWTID string) (func(), error) {
	var sem chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		sem = s.mergeLocks[integrationWTID]
		if sem == nil {
			sem = make(chan struct{}, 1)
			s.mergeLocks[integrationWTID] = sem
		}
		return nil
	})
	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

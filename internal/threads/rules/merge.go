package rules

import (
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// ChildMergeBackKind classifies DecideChildMergeBack's decision.
type ChildMergeBackKind string

const (
	MergeBackProceed              ChildMergeBackKind = "proceed"
	MergeBackAlreadyUpToDate      ChildMergeBackKind = "already_up_to_date"
	MergeBackBlockedDirtyChild    ChildMergeBackKind = "blocked_dirty_child"
	MergeBackBlockedDirtyParent   ChildMergeBackKind = "blocked_dirty_parent"
	MergeBackBlockedActiveSession ChildMergeBackKind = "blocked_active_session"
	MergeBackBlockedUnavailable   ChildMergeBackKind = "blocked_unavailable"
	MergeBackInvalidFacts         ChildMergeBackKind = "invalid_facts"
)

// ChildMergeBackFacts carries pre-merge observations for a child worktree and
// its parent integration worktree.
type ChildMergeBackFacts struct {
	ChildWorktreeID     string
	ParentWorktreeID    string
	ChildRole           projectstate.WorktreeRole
	ParentRole          projectstate.WorktreeRole
	ChildAvailability   projectstate.WorktreeAvailability
	ParentAvailability  projectstate.WorktreeAvailability
	ChildBranch         string
	ParentBranch        string
	ChildDirty          bool
	ParentDirty         bool
	CommitsAhead        int
	ChildActiveSession  bool
	ParentActiveSession bool
}

// ChildMergeBackDecision determines whether a child worktree can safely be
// merged back into its parent integration branch without silent overwrites.
type ChildMergeBackDecision struct {
	Kind   ChildMergeBackKind
	Reason string
}

// DecideChildMergeBack refuses any merge that could overwrite uncommitted work
// or collide with an active harness session, and distinguishes already-merged
// child branches from actionable merge-backs.
func DecideChildMergeBack(f ChildMergeBackFacts) ChildMergeBackDecision {
	switch {
	case !validBounded(strings.TrimSpace(f.ChildWorktreeID), MaxIdentityBytes):
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "child_worktree_id is required"}
	case !validBounded(strings.TrimSpace(f.ParentWorktreeID), MaxIdentityBytes):
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "parent_worktree_id is required"}
	case f.ChildWorktreeID == f.ParentWorktreeID:
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "child and parent worktree must differ"}
	case f.ChildRole != projectstate.WorktreeChild:
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "source worktree must have role 'child'"}
	case f.ParentRole != projectstate.WorktreeIntegration:
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "target worktree must have role 'integration'"}
	case !validBounded(strings.TrimSpace(f.ChildBranch), MaxBranchBytes) || !validBounded(strings.TrimSpace(f.ParentBranch), MaxBranchBytes):
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "child and parent branch names are required"}
	case strings.TrimSpace(f.ChildBranch) == strings.TrimSpace(f.ParentBranch):
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "child and parent branch names must differ"}
	case f.CommitsAhead < 0:
		return ChildMergeBackDecision{Kind: MergeBackInvalidFacts, Reason: "commits_ahead must be non-negative"}
	}

	if f.ChildAvailability != projectstate.WorktreeAvailable {
		return ChildMergeBackDecision{
			Kind:   MergeBackBlockedUnavailable,
			Reason: fmt.Sprintf("child worktree %s is %s", f.ChildWorktreeID, f.ChildAvailability),
		}
	}
	if f.ParentAvailability != projectstate.WorktreeAvailable {
		return ChildMergeBackDecision{
			Kind:   MergeBackBlockedUnavailable,
			Reason: fmt.Sprintf("parent integration worktree %s is %s", f.ParentWorktreeID, f.ParentAvailability),
		}
	}
	if f.ChildActiveSession || f.ParentActiveSession {
		return ChildMergeBackDecision{
			Kind:   MergeBackBlockedActiveSession,
			Reason: "cannot merge back while a harness session is active in the child or integration worktree",
		}
	}
	if f.ChildDirty {
		return ChildMergeBackDecision{
			Kind:   MergeBackBlockedDirtyChild,
			Reason: "child worktree has uncommitted changes; commit or discard them before merge-back",
		}
	}
	if f.ParentDirty {
		return ChildMergeBackDecision{
			Kind:   MergeBackBlockedDirtyParent,
			Reason: "integration worktree has uncommitted changes; commit or stash them before merge-back",
		}
	}
	if f.CommitsAhead == 0 {
		return ChildMergeBackDecision{
			Kind:   MergeBackAlreadyUpToDate,
			Reason: "child branch has no new commits ahead of integration branch",
		}
	}
	return ChildMergeBackDecision{
		Kind:   MergeBackProceed,
		Reason: fmt.Sprintf("safe to merge %d commit(s) from %s into %s", f.CommitsAhead, f.ChildBranch, f.ParentBranch),
	}
}

// ChildAutoCleanupKind classifies DecideChildAutoCleanup's decision.
type ChildAutoCleanupKind string

const (
	ChildCleanupRemove  ChildAutoCleanupKind = "remove"
	ChildCleanupKeep    ChildAutoCleanupKind = "keep"
	ChildCleanupBlocked ChildAutoCleanupKind = "blocked"
)

// ChildAutoCleanupFacts holds post-merge observations for automatic child
// worktree cleanup (approved CON-8 policy: clean up immediately only when clean
// and fully merged, unless caller explicitly requested KeepChild).
type ChildAutoCleanupFacts struct {
	MergeSucceeded            bool
	KeepChild                 bool
	ChildDirty                bool
	UnmergedCommitsAfterMerge int
	ChildActiveSession        bool
}

// ChildAutoCleanupDecision reports whether to immediately remove a child
// worktree after merge-back.
type ChildAutoCleanupDecision struct {
	Kind   ChildAutoCleanupKind
	Reason string
}

// DecideChildAutoCleanup determines whether a merged child worktree can be
// safely removed immediately after merge-back.
func DecideChildAutoCleanup(f ChildAutoCleanupFacts) ChildAutoCleanupDecision {
	switch {
	case !f.MergeSucceeded:
		return ChildAutoCleanupDecision{Kind: ChildCleanupBlocked, Reason: "merge-back did not succeed; preserving child worktree intact"}
	case f.KeepChild:
		return ChildAutoCleanupDecision{Kind: ChildCleanupKeep, Reason: "caller requested keep_child=true"}
	case f.ChildActiveSession:
		return ChildAutoCleanupDecision{Kind: ChildCleanupBlocked, Reason: "child worktree has an active session; deferring cleanup"}
	case f.ChildDirty:
		return ChildAutoCleanupDecision{Kind: ChildCleanupBlocked, Reason: "child worktree became dirty; preserving it to prevent data loss"}
	case f.UnmergedCommitsAfterMerge > 0:
		return ChildAutoCleanupDecision{Kind: ChildCleanupBlocked, Reason: "child worktree still has unmerged commits; preserving it"}
	default:
		return ChildAutoCleanupDecision{Kind: ChildCleanupRemove, Reason: "child worktree is clean and fully merged into integration branch"}
	}
}

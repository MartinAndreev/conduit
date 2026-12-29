package rules

import (
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// WorktreeDeletionKind classifies DecideWorktreeDeletionSafety's decision.
type WorktreeDeletionKind string

const (
	DeletionAllowedClean              WorktreeDeletionKind = "allowed_clean"
	DeletionAllowedConfirmed          WorktreeDeletionKind = "allowed_confirmed"
	DeletionRequiresHumanConfirmation WorktreeDeletionKind = "requires_human_confirmation"
	DeletionBlockedHasChildren        WorktreeDeletionKind = "blocked_has_children"
	DeletionBlockedActiveSession      WorktreeDeletionKind = "blocked_active_session"
	DeletionNotFound                  WorktreeDeletionKind = "not_found"
	DeletionInvalidFacts              WorktreeDeletionKind = "invalid_facts"
)

// WorktreeDeletionFacts summarizes live Git and runtime state before deleting
// a worktree.
type WorktreeDeletionFacts struct {
	WorktreeID                string
	Role                      projectstate.WorktreeRole
	Found                     bool
	ChildCount                int64
	ActiveSessions            int
	IsMissingOnDisk           bool
	Dirty                     bool
	UnpushedCommits           int
	UnmergedIntoParentCommits int
	HumanConfirmed            bool
	// BranchStays means that only the folder goes. Commits on the branch are safe then.
	BranchStays bool
	// DetachedHead means that commits here can be on no branch at all.
	DetachedHead bool
}

// WorktreeDeletionDecision determines whether deleting a worktree is allowed
// or requires explicit human confirmation.
type WorktreeDeletionDecision struct {
	Kind   WorktreeDeletionKind
	Reason string
}

// DecideWorktreeDeletionSafety protects against losing uncommitted changes or
// unpushed/unmerged commits when removing a worktree (spec 017).
func DecideWorktreeDeletionSafety(f WorktreeDeletionFacts) WorktreeDeletionDecision {
	switch {
	case !validBounded(strings.TrimSpace(f.WorktreeID), MaxIdentityBytes):
		return WorktreeDeletionDecision{Kind: DeletionInvalidFacts, Reason: "worktree_id is required"}
	case f.ChildCount < 0 || f.ActiveSessions < 0 || f.UnpushedCommits < 0 || f.UnmergedIntoParentCommits < 0:
		return WorktreeDeletionDecision{Kind: DeletionInvalidFacts, Reason: "counts must be non-negative"}
	case !f.Found:
		return WorktreeDeletionDecision{Kind: DeletionNotFound, Reason: "worktree does not exist in project"}
	case !projectstate.ValidWorktreeRole(f.Role):
		return WorktreeDeletionDecision{Kind: DeletionInvalidFacts, Reason: "unknown worktree role"}
	case f.ChildCount > 0:
		return WorktreeDeletionDecision{Kind: DeletionBlockedHasChildren, Reason: "cannot delete worktree while child worktrees still exist"}
	case f.ActiveSessions > 0:
		return WorktreeDeletionDecision{Kind: DeletionBlockedActiveSession, Reason: "cannot delete worktree while a harness session is active"}
	}

	if f.IsMissingOnDisk {
		return WorktreeDeletionDecision{
			Kind:   DeletionAllowedClean,
			Reason: "worktree directory is already missing on disk; metadata can be cleaned up safely",
		}
	}

	hasUnmergedChildWork := f.Role == projectstate.WorktreeChild && f.UnmergedIntoParentCommits > 0
	if f.BranchStays {
		f.UnpushedCommits, hasUnmergedChildWork = 0, false
	}
	looseCommits := f.BranchStays && f.DetachedHead
	atRisk := f.Dirty || f.UnpushedCommits > 0 || hasUnmergedChildWork || looseCommits
	if atRisk {
		if f.HumanConfirmed {
			return WorktreeDeletionDecision{
				Kind:   DeletionAllowedConfirmed,
				Reason: "human explicitly confirmed deletion of worktree with local changes or unpushed/unmerged commits",
			}
		}
		var reasons []string
		if f.Dirty {
			reasons = append(reasons, "uncommitted changes")
		}
		if f.UnpushedCommits > 0 {
			reasons = append(reasons, fmt.Sprintf("%d unpushed commit(s)", f.UnpushedCommits))
		}
		if hasUnmergedChildWork {
			reasons = append(reasons, fmt.Sprintf("%d commit(s) not merged into parent integration branch", f.UnmergedIntoParentCommits))
		}
		if looseCommits {
			reasons = append(reasons, "a checkout that is on no branch")
		}
		return WorktreeDeletionDecision{
			Kind:   DeletionRequiresHumanConfirmation,
			Reason: fmt.Sprintf("worktree has %s; explicit human confirmation is required", strings.Join(reasons, ", ")),
		}
	}

	return WorktreeDeletionDecision{
		Kind:   DeletionAllowedClean,
		Reason: "worktree is clean with no unpushed or unmerged commits",
	}
}

// KeptReasonOf explains why archiving a thread left a worktree on the disk.
func KeptReasonOf(kind WorktreeDeletionKind) KeptReason {
	switch kind {
	case DeletionRequiresHumanConfirmation:
		return KeptUnsaved
	case DeletionBlockedHasChildren:
		return KeptForChild
	case DeletionBlockedActiveSession:
		return KeptInUse
	}
	return KeptFailed
}

// KeptReason is why a worktree of an archived thread is still there.
type KeptReason string

const (
	// KeptUnsaved means that the folder has work that its branch does not have.
	KeptUnsaved KeptReason = "unsaved"
	// KeptForChild means that a worktree made from this one is kept.
	KeptForChild KeptReason = "child_kept"
	// KeptInUse means that a bot has not stopped yet.
	KeptInUse KeptReason = "in_use"
	// KeptFailed means that Git refused or something else went wrong.
	KeptFailed KeptReason = "failed"
)

// ThreadPromotionKind classifies DecideThreadPromotion's decision.
type ThreadPromotionKind string

const (
	PromotionAllowed    ThreadPromotionKind = "allowed"
	PromotionAlreadyTask ThreadPromotionKind = "already_task"
	PromotionRejected   ThreadPromotionKind = "rejected"
)

// ThreadPromotionFacts holds the facts for promoting a free thread into a
// task/PR-backed thread.
type ThreadPromotionFacts struct {
	CurrentKind    ThreadKind
	CurrentStatus  ThreadStatus
	LinkedTaskKind LinkedTaskKind
	LinkedTaskID   string
}

// ThreadPromotionDecision describes whether a thread can be promoted.
type ThreadPromotionDecision struct {
	Kind   ThreadPromotionKind
	Reason string
}

// DecideThreadPromotion enforces free -> task promotion invariants.
func DecideThreadPromotion(f ThreadPromotionFacts) ThreadPromotionDecision {
	if !ValidThreadKind(f.CurrentKind) || !ValidThreadStatus(f.CurrentStatus) {
		return ThreadPromotionDecision{Kind: PromotionRejected, Reason: "invalid current thread kind or status"}
	}
	if f.CurrentStatus == ThreadStatusArchived {
		return ThreadPromotionDecision{Kind: PromotionRejected, Reason: "archived threads cannot be promoted"}
	}
	hasKind := strings.TrimSpace(string(f.LinkedTaskKind)) != ""
	hasID := strings.TrimSpace(f.LinkedTaskID) != ""
	if hasKind != hasID {
		return ThreadPromotionDecision{Kind: PromotionRejected, Reason: "linked_task_kind and linked_task_id must be provided together"}
	}
	if hasKind {
		if !ValidLinkedTaskKind(f.LinkedTaskKind) {
			return ThreadPromotionDecision{Kind: PromotionRejected, Reason: "unknown linked_task_kind"}
		}
		if !validBounded(strings.TrimSpace(f.LinkedTaskID), MaxIdentityBytes) {
			return ThreadPromotionDecision{Kind: PromotionRejected, Reason: "linked_task_id exceeds 256 bytes"}
		}
	}
	if f.CurrentKind == ThreadKindTask {
		return ThreadPromotionDecision{Kind: PromotionAlreadyTask, Reason: "thread is already a task thread"}
	}
	return ThreadPromotionDecision{Kind: PromotionAllowed, Reason: "free thread can be promoted to a task thread"}
}

// PRMergeGuardKind classifies DecidePRMergeGuard's decision.
type PRMergeGuardKind string

const (
	PRMergeHumanEligible PRMergeGuardKind = "human_eligible"
	PRMergeForbidden     PRMergeGuardKind = "forbidden"
)

// PRMergeGuardFacts carries caller identity and provenance for any PR merge check.
type PRMergeGuardFacts struct {
	Actor               projectstate.Actor
	ExplicitHumanAction bool
	ViaMCP              bool
}

// PRMergeGuardDecision encodes spec 017's hard boundary: PR merge into the
// target branch is always an explicit human action and never executable by bots
// or MCP tools.
type PRMergeGuardDecision struct {
	Kind   PRMergeGuardKind
	Reason string
}

// DecidePRMergeGuard unconditionally refuses bot, system, or MCP PR merges.
func DecidePRMergeGuard(f PRMergeGuardFacts) PRMergeGuardDecision {
	if f.ViaMCP {
		return PRMergeGuardDecision{Kind: PRMergeForbidden, Reason: "PR merge is permanently forbidden via MCP tools"}
	}
	if f.Actor != projectstate.ActorHuman {
		return PRMergeGuardDecision{Kind: PRMergeForbidden, Reason: "only a human actor may initiate a PR merge"}
	}
	if !f.ExplicitHumanAction {
		return PRMergeGuardDecision{Kind: PRMergeForbidden, Reason: "PR merge requires an explicit human action"}
	}
	return PRMergeGuardDecision{Kind: PRMergeHumanEligible, Reason: "explicit human PR merge action is eligible"}
}

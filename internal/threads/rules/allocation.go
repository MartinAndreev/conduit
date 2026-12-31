package rules

import (
	"fmt"
	"strings"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// WorktreeAllocationKind classifies DecideWorktreeAllocation's decision.
type WorktreeAllocationKind string

const (
	// AllocationReadOnlyRepoRoot runs a read-only agent in the main repository
	// root because a free thread has no integration worktree provisioned yet.
	AllocationReadOnlyRepoRoot WorktreeAllocationKind = "read_only_repo_root"
	// AllocationProjectFolderWriter runs a writer in the project folder itself,
	// because without git history there is nothing to make a worktree from.
	AllocationProjectFolderWriter WorktreeAllocationKind = "project_folder_writer"
	// AllocationIntegrationReadOnly runs a read-only agent directly in the
	// thread's main integration worktree without allocating a child worktree.
	AllocationIntegrationReadOnly WorktreeAllocationKind = "integration_read_only"
	// AllocationIntegrationWriter runs a single or sequential dependent writer
	// directly in the thread's main integration worktree.
	AllocationIntegrationWriter WorktreeAllocationKind = "integration_writer"
	// AllocationProvisionIntegrationThenWrite indicates that a writer needs an
	// integration worktree provisioned for the thread before running.
	AllocationProvisionIntegrationThenWrite WorktreeAllocationKind = "provision_integration_then_write"
	// AllocationReuseChildWriter reuses the requesting writer's existing
	// available child worktree in this thread.
	AllocationReuseChildWriter WorktreeAllocationKind = "reuse_child_writer"
	// AllocationCreateChildWriter allocates a new child worktree branched from
	// the integration branch HEAD so parallel writers never collide on files
	// or git index.
	AllocationCreateChildWriter WorktreeAllocationKind = "create_child_writer"
	// AllocationBlocked refuses worktree allocation due to thread state,
	// unavailable integration worktree, or invalid facts.
	AllocationBlocked WorktreeAllocationKind = "blocked"
)

// WorktreeAllocationFacts supplies the explicit snapshot used by
// DecideWorktreeAllocation. Callers read active leases under lock and supply
// copied facts here.
type WorktreeAllocationFacts struct {
	ThreadKind                   ThreadKind
	ThreadStatus                 ThreadStatus
	BotID                        string
	BotRole                      mcprules.Role
	WorkspaceWritable            bool
	IntegrationWorktreeID        string
	IntegrationAvailability      projectstate.WorktreeAvailability
	ActiveIntegrationWriterBotID string
	ExistingChildWorktreeID      string
	ExistingChildAvailability    projectstate.WorktreeAvailability
	ExistingChildHasWork         bool
	IntegrationDirty             bool
	ParallelWriterCount          int
	ForceIsolatedChild           bool
}

// WorktreeAllocationDecision explains which worktree (if any) a bot turn should use.
type WorktreeAllocationDecision struct {
	Kind             WorktreeAllocationKind
	TargetWorktreeID string
	Reason           string
}

// DecideWorktreeAllocation implements spec 017's hybrid worktree policy:
//   - Read-only agents (@reviewer, @architect, @assistant, or !WorkspaceWritable)
//     read directly from the integration worktree when present (or repo root for
//     a free thread without one).
//   - A single active writer or sequential dependent writer runs directly in the
//     thread's main integration worktree (avoiding unnecessary merges).
//   - Parallel independent writers (when another writer already holds the
//     integration worktree, when ParallelWriterCount > 1 in a concurrent wave,
//     or when ForceIsolatedChild is requested) receive isolated child worktrees
//     branched from the integration branch HEAD.
func DecideWorktreeAllocation(f WorktreeAllocationFacts) WorktreeAllocationDecision {
	if !ValidThreadKind(f.ThreadKind) {
		return WorktreeAllocationDecision{Kind: AllocationBlocked, Reason: "unknown thread kind"}
	}
	if !ValidThreadStatus(f.ThreadStatus) {
		return WorktreeAllocationDecision{Kind: AllocationBlocked, Reason: "unknown thread status"}
	}
	if f.ThreadStatus == ThreadStatusArchived {
		return WorktreeAllocationDecision{Kind: AllocationBlocked, Reason: "cannot allocate worktree for an archived thread"}
	}
	botID := strings.TrimSpace(f.BotID)
	if !validBounded(botID, MaxIdentityBytes) {
		return WorktreeAllocationDecision{Kind: AllocationBlocked, Reason: "bot_id is required for worktree allocation"}
	}
	if f.ParallelWriterCount < 0 {
		return WorktreeAllocationDecision{Kind: AllocationBlocked, Reason: "parallel_writer_count must be non-negative"}
	}

	isWriter := f.WorkspaceWritable && !isReadOnlyRole(f.BotRole)
	hasIntegration := strings.TrimSpace(f.IntegrationWorktreeID) != ""

	if !isWriter {
		if !hasIntegration {
			if f.ThreadKind == ThreadKindFree {
				return WorktreeAllocationDecision{
					Kind:   AllocationReadOnlyRepoRoot,
					Reason: "read-only agent on free thread without integration worktree runs against repository root",
				}
			}
			return WorktreeAllocationDecision{
				Kind:   AllocationBlocked,
				Reason: "task thread has no integration worktree provisioned for read-only inspection",
			}
		}
		if f.IntegrationAvailability != projectstate.WorktreeAvailable {
			return WorktreeAllocationDecision{
				Kind:   AllocationBlocked,
				Reason: fmt.Sprintf("integration worktree %s is %s", f.IntegrationWorktreeID, f.IntegrationAvailability),
			}
		}
		return WorktreeAllocationDecision{
			Kind:             AllocationIntegrationReadOnly,
			TargetWorktreeID: f.IntegrationWorktreeID,
			Reason:           "read-only agent inspects the main integration worktree directly",
		}
	}

	// Writer path.
	if !hasIntegration {
		return WorktreeAllocationDecision{
			Kind:   AllocationProvisionIntegrationThenWrite,
			Reason: "writer requires an integration worktree to be provisioned before editing",
		}
	}
	if f.IntegrationAvailability != projectstate.WorktreeAvailable {
		return WorktreeAllocationDecision{
			Kind:   AllocationBlocked,
			Reason: fmt.Sprintf("integration worktree %s is %s and cannot accept writers", f.IntegrationWorktreeID, f.IntegrationAvailability),
		}
	}

	activeHolder := strings.TrimSpace(f.ActiveIntegrationWriterBotID)
	childID := strings.TrimSpace(f.ExistingChildWorktreeID)

	// Never strand a bot's conflicted child worktree by falling back to
	// integration or spawning a second orphaned child.
	if childID != "" && f.ExistingChildAvailability == projectstate.WorktreeConflict {
		return WorktreeAllocationDecision{
			Kind:             AllocationBlocked,
			TargetWorktreeID: childID,
			Reason:           fmt.Sprintf("child worktree %s for %s has an unresolved merge-back conflict; resolve and commit in that worktree before starting new turns", childID, botID),
		}
	}

	// Keep the writer in its existing child worktree whenever that child still
	// holds uncommitted edits or unmerged commits, so it is never locked out of
	// its own work on a subsequent single-bot turn.
	if childID != "" && f.ExistingChildAvailability == projectstate.WorktreeAvailable && f.ExistingChildHasWork {
		return WorktreeAllocationDecision{
			Kind:             AllocationReuseChildWriter,
			TargetWorktreeID: childID,
			Reason:           fmt.Sprintf("reusing existing child worktree %s for %s because it has uncommitted or unmerged work", childID, botID),
		}
	}

	// Avoid branching fresh child worktrees off HEAD while integration itself
	// has uncommitted edits (which would strand edits and block merge-back).
	if f.IntegrationDirty && !f.ForceIsolatedChild {
		if activeHolder == "" || activeHolder == botID {
			return WorktreeAllocationDecision{
				Kind:             AllocationIntegrationWriter,
				TargetWorktreeID: f.IntegrationWorktreeID,
				Reason:           "integration worktree has uncommitted changes; routing writer there sequentially instead of branching an isolated child",
			}
		}
		return WorktreeAllocationDecision{
			Kind:             AllocationBlocked,
			TargetWorktreeID: f.IntegrationWorktreeID,
			Reason:           fmt.Sprintf("integration worktree %s has uncommitted changes while %s is actively writing; finish or commit integration changes before starting parallel writers", f.IntegrationWorktreeID, activeHolder),
		}
	}

	needsChild := f.ForceIsolatedChild || f.ParallelWriterCount > 1 || (activeHolder != "" && activeHolder != botID)

	if !needsChild {
		return WorktreeAllocationDecision{
			Kind:             AllocationIntegrationWriter,
			TargetWorktreeID: f.IntegrationWorktreeID,
			Reason:           "single or sequential writer runs directly in the main integration worktree",
		}
	}

	if childID != "" && f.ExistingChildAvailability == projectstate.WorktreeAvailable {
		return WorktreeAllocationDecision{
			Kind:             AllocationReuseChildWriter,
			TargetWorktreeID: childID,
			Reason:           fmt.Sprintf("reusing existing available child worktree %s for parallel writer %s", childID, botID),
		}
	}

	return WorktreeAllocationDecision{
		Kind:             AllocationCreateChildWriter,
		TargetWorktreeID: f.IntegrationWorktreeID,
		Reason:           fmt.Sprintf("allocating isolated child worktree from integration worktree %s for parallel writer %s", f.IntegrationWorktreeID, botID),
	}
}

func isReadOnlyRole(role mcprules.Role) bool {
	return role == mcprules.RoleReviewer || role == mcprules.RoleArchitect || role == mcprules.RoleAssistant
}

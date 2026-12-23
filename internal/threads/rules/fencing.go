package rules

import (
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectstate"
)

// WorktreeFencingKind classifies DecideWorktreeFencing's decision.
type WorktreeFencingKind string

const (
	FenceAllowed        WorktreeFencingKind = "allowed"
	FenceMissing        WorktreeFencingKind = "missing"
	FenceNotGitWorktree WorktreeFencingKind = "not_git_worktree"
	FencePathMismatch   WorktreeFencingKind = "path_mismatch"
	FenceBranchMismatch WorktreeFencingKind = "branch_mismatch"
	FenceScopeMismatch  WorktreeFencingKind = "scope_mismatch"
	FenceUnavailable    WorktreeFencingKind = "unavailable"
	FenceInvalidFacts   WorktreeFencingKind = "invalid_facts"
)

// WorktreeFencingFacts carries expected worktree identity and live filesystem/Git
// observations collected before launching a harness session.
type WorktreeFencingFacts struct {
	ExpectedProjectID        string
	ActualProjectID          string
	ExpectedThreadID         string
	ActualThreadID           string
	ExpectedWorktreeID       string
	ActualWorktreeID         string
	ExpectedCanonicalPath    string
	ResolvedCanonicalPath    string
	GitToplevelCanonicalPath string
	ExpectedBranch           string
	ActualBranch             string
	DirectoryExists          bool
	IsValidGitWorktree       bool
	Availability             projectstate.WorktreeAvailability
}

// WorktreeFencingDecision reports whether launching a harness in the target
// worktree is safe.
type WorktreeFencingDecision struct {
	Kind   WorktreeFencingKind
	Reason string
}

// DecideWorktreeFencing verifies canonical path identity (including macOS
// /var -> /private/var resolution), git worktree toplevel match, branch
// identity, scope ownership, and availability before harness startup.
func DecideWorktreeFencing(f WorktreeFencingFacts) WorktreeFencingDecision {
	switch {
	case !validBounded(strings.TrimSpace(f.ExpectedProjectID), MaxIdentityBytes):
		return WorktreeFencingDecision{Kind: FenceInvalidFacts, Reason: "expected project_id is required"}
	case !validBounded(strings.TrimSpace(f.ExpectedWorktreeID), MaxIdentityBytes):
		return WorktreeFencingDecision{Kind: FenceInvalidFacts, Reason: "expected worktree_id is required"}
	case !validBounded(strings.TrimSpace(f.ExpectedCanonicalPath), MaxPathBytes):
		return WorktreeFencingDecision{Kind: FenceInvalidFacts, Reason: "expected canonical_path is required"}
	case !validBounded(strings.TrimSpace(f.ExpectedBranch), MaxBranchBytes):
		return WorktreeFencingDecision{Kind: FenceInvalidFacts, Reason: "expected branch is required"}
	case !projectstate.ValidWorktreeAvailability(f.Availability):
		return WorktreeFencingDecision{Kind: FenceInvalidFacts, Reason: "unknown worktree availability"}
	}

	if strings.TrimSpace(f.ActualProjectID) != strings.TrimSpace(f.ExpectedProjectID) ||
		strings.TrimSpace(f.ActualWorktreeID) != strings.TrimSpace(f.ExpectedWorktreeID) ||
		(strings.TrimSpace(f.ExpectedThreadID) != "" && strings.TrimSpace(f.ActualThreadID) != strings.TrimSpace(f.ExpectedThreadID)) {
		return WorktreeFencingDecision{
			Kind:   FenceScopeMismatch,
			Reason: "worktree does not belong to the requested project/thread scope",
		}
	}

	if f.Availability != projectstate.WorktreeAvailable {
		return WorktreeFencingDecision{
			Kind:   FenceUnavailable,
			Reason: fmt.Sprintf("worktree %s has availability %s", f.ExpectedWorktreeID, f.Availability),
		}
	}

	if !f.DirectoryExists {
		return WorktreeFencingDecision{
			Kind:   FenceMissing,
			Reason: fmt.Sprintf("worktree directory %s does not exist on disk", f.ExpectedCanonicalPath),
		}
	}

	if strings.TrimSpace(f.ResolvedCanonicalPath) != strings.TrimSpace(f.ExpectedCanonicalPath) {
		return WorktreeFencingDecision{
			Kind:   FencePathMismatch,
			Reason: fmt.Sprintf("canonical path mismatch: expected %s, resolved %s", f.ExpectedCanonicalPath, f.ResolvedCanonicalPath),
		}
	}

	if !f.IsValidGitWorktree {
		return WorktreeFencingDecision{
			Kind:   FenceNotGitWorktree,
			Reason: fmt.Sprintf("directory %s is not a valid git worktree", f.ExpectedCanonicalPath),
		}
	}

	if strings.TrimSpace(f.GitToplevelCanonicalPath) != strings.TrimSpace(f.ExpectedCanonicalPath) {
		return WorktreeFencingDecision{
			Kind:   FencePathMismatch,
			Reason: fmt.Sprintf("git toplevel mismatch: expected %s, observed %s", f.ExpectedCanonicalPath, f.GitToplevelCanonicalPath),
		}
	}

	if strings.TrimSpace(f.ActualBranch) != strings.TrimSpace(f.ExpectedBranch) {
		return WorktreeFencingDecision{
			Kind:   FenceBranchMismatch,
			Reason: fmt.Sprintf("branch mismatch: expected %s, checked out %q", f.ExpectedBranch, f.ActualBranch),
		}
	}

	return WorktreeFencingDecision{
		Kind:   FenceAllowed,
		Reason: "canonical path, git worktree toplevel, branch, and scope verified",
	}
}

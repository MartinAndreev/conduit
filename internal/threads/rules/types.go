// Package rules owns pure, deterministic business and technical policy rules
// for Conduit threads, hybrid worktree allocation (integration + parallel child),
// canonical path fencing, safe merge-back, dirty deletion protection, and the
// human-only PR merge boundary (CON-8 / spec 017).
//
// This package performs no I/O, acquires no locks, and imports no infrastructure
// or parent packages (owner -> rules).
package rules

import (
	"regexp"
	"slices"
	"strings"
)

const (
	MaxIdentityBytes        = 256
	MaxSlugBytes            = 128
	MaxTitleBytes           = 512
	MaxBranchBytes          = 256
	MaxPathBytes            = 4096
	MaxConflictMessageBytes = 4096
)

// ThreadKind distinguishes lightweight free threads from task/PR-backed threads.
type ThreadKind string

const (
	ThreadKindFree ThreadKind = "free"
	ThreadKindTask ThreadKind = "task"
)

func ThreadKinds() []ThreadKind          { return []ThreadKind{ThreadKindFree, ThreadKindTask} }
func ValidThreadKind(k ThreadKind) bool  { return slices.Contains(ThreadKinds(), k) }

// ThreadStatus is the lifecycle state of a project thread.
type ThreadStatus string

const (
	ThreadStatusActive   ThreadStatus = "active"
	ThreadStatusArchived ThreadStatus = "archived"
)

func ThreadStatuses() []ThreadStatus         { return []ThreadStatus{ThreadStatusActive, ThreadStatusArchived} }
func ValidThreadStatus(s ThreadStatus) bool  { return slices.Contains(ThreadStatuses(), s) }

// LinkedTaskKind identifies the source system of a 1:1 linked task.
type LinkedTaskKind string

const (
	LinkedTaskKanbanCard    LinkedTaskKind = "kanban_card"
	LinkedTaskExternalStory LinkedTaskKind = "external_story"
)

func LinkedTaskKinds() []LinkedTaskKind {
	return []LinkedTaskKind{LinkedTaskKanbanCard, LinkedTaskExternalStory}
}

func ValidLinkedTaskKind(k LinkedTaskKind) bool { return slices.Contains(LinkedTaskKinds(), k) }

// WorktreeLayoutMode selects where Conduit creates new worktrees for a project.
type WorktreeLayoutMode string

const (
	// WorktreeLayoutConduitHome places worktrees under ~/.conduit/worktrees/<project>/<slug>.
	WorktreeLayoutConduitHome WorktreeLayoutMode = "conduit_home"
	// WorktreeLayoutSibling places worktrees in a sibling directory next to the repo
	// (../<repo>-worktrees/<slug>).
	WorktreeLayoutSibling WorktreeLayoutMode = "sibling"
)

func WorktreeLayoutModes() []WorktreeLayoutMode {
	return []WorktreeLayoutMode{WorktreeLayoutConduitHome, WorktreeLayoutSibling}
}

func ValidWorktreeLayoutMode(m WorktreeLayoutMode) bool {
	return slices.Contains(WorktreeLayoutModes(), m)
}

var nonSlugRunes = regexp.MustCompile(`[^a-z0-9]+`)

// NormalizeSlug converts free-form text into a deterministic, lowercase,
// ASCII kebab-case slug safe for Git refs and filesystem directory names.
func NormalizeSlug(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	cleaned := nonSlugRunes.ReplaceAllString(lower, "-")
	cleaned = strings.Trim(cleaned, "-")
	if len(cleaned) > MaxSlugBytes {
		cleaned = strings.TrimRight(cleaned[:MaxSlugBytes], "-")
	}
	return cleaned
}

// BuildBranchName constructs a canonical, Git-ref-safe Conduit branch name for
// either an integration worktree (childSlug == "") or a child worktree.
// Integration uses "conduit/<thread>" and child uses "conduit-child/<thread>/<child>"
// so Git's hierarchical refs/heads namespace never collides between parent and
// child branches.
func BuildBranchName(threadSlug, childSlug string) string {
	t := NormalizeSlug(threadSlug)
	if t == "" {
		return ""
	}
	if strings.TrimSpace(childSlug) == "" {
		return truncateBranch("conduit/" + t)
	}
	c := NormalizeSlug(childSlug)
	if c == "" {
		return ""
	}
	return truncateBranch("conduit-child/" + t + "/" + c)
}

func truncateBranch(name string) string {
	if len(name) <= MaxBranchBytes {
		return name
	}
	return strings.TrimRight(name[:MaxBranchBytes], "/-")
}

func validBounded(s string, max int) bool {
	return len(s) >= 1 && len(s) <= max && !strings.ContainsRune(s, 0)
}

// Package threads owns Conduit's thread domain entities, worktree metadata
// types, typed errors, and consumer-side persistence/Git ports (CON-8 / spec 017).
//
// This package performs no I/O and depends strictly inward on
// internal/threads/rules and internal/projectstate.
package threads

import (
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/threads/rules"
)

const (
	MaxIdentityBytes        = rules.MaxIdentityBytes
	MaxSlugBytes            = rules.MaxSlugBytes
	MaxTitleBytes           = rules.MaxTitleBytes
	MaxBranchBytes          = rules.MaxBranchBytes
	MaxPathBytes            = rules.MaxPathBytes
	MaxConflictMessageBytes = rules.MaxConflictMessageBytes
)

type (
	ThreadKind         = rules.ThreadKind
	ThreadStatus       = rules.ThreadStatus
	LinkedTaskKind     = rules.LinkedTaskKind
	WorktreeLayoutMode = rules.WorktreeLayoutMode

	WorktreeAllocationKind     = rules.WorktreeAllocationKind
	WorktreeAllocationFacts    = rules.WorktreeAllocationFacts
	WorktreeAllocationDecision = rules.WorktreeAllocationDecision

	WorktreeFencingKind     = rules.WorktreeFencingKind
	WorktreeFencingFacts    = rules.WorktreeFencingFacts
	WorktreeFencingDecision = rules.WorktreeFencingDecision

	ChildMergeBackKind     = rules.ChildMergeBackKind
	ChildMergeBackFacts    = rules.ChildMergeBackFacts
	ChildMergeBackDecision = rules.ChildMergeBackDecision

	ChildAutoCleanupKind     = rules.ChildAutoCleanupKind
	ChildAutoCleanupFacts    = rules.ChildAutoCleanupFacts
	ChildAutoCleanupDecision = rules.ChildAutoCleanupDecision

	WorktreeDeletionKind     = rules.WorktreeDeletionKind
	WorktreeDeletionFacts    = rules.WorktreeDeletionFacts
	WorktreeDeletionDecision = rules.WorktreeDeletionDecision

	ThreadPromotionKind     = rules.ThreadPromotionKind
	ThreadPromotionFacts    = rules.ThreadPromotionFacts
	ThreadPromotionDecision = rules.ThreadPromotionDecision

	PRMergeGuardKind     = rules.PRMergeGuardKind
	PRMergeGuardFacts    = rules.PRMergeGuardFacts
	PRMergeGuardDecision = rules.PRMergeGuardDecision
)

const (
	ThreadKindFree = rules.ThreadKindFree
	ThreadKindTask = rules.ThreadKindTask

	ThreadStatusActive   = rules.ThreadStatusActive
	ThreadStatusArchived = rules.ThreadStatusArchived

	LinkedTaskKanbanCard    = rules.LinkedTaskKanbanCard
	LinkedTaskExternalStory = rules.LinkedTaskExternalStory

	WorktreeLayoutConduitHome = rules.WorktreeLayoutConduitHome
	WorktreeLayoutSibling     = rules.WorktreeLayoutSibling
)

func ThreadKinds() []ThreadKind                 { return rules.ThreadKinds() }
func ValidThreadKind(k ThreadKind) bool         { return rules.ValidThreadKind(k) }
func ThreadStatuses() []ThreadStatus            { return rules.ThreadStatuses() }
func ValidThreadStatus(s ThreadStatus) bool     { return rules.ValidThreadStatus(s) }
func LinkedTaskKinds() []LinkedTaskKind         { return rules.LinkedTaskKinds() }
func ValidLinkedTaskKind(k LinkedTaskKind) bool { return rules.ValidLinkedTaskKind(k) }
func ValidWorktreeLayoutMode(m WorktreeLayoutMode) bool {
	return rules.ValidWorktreeLayoutMode(m)
}
func NormalizeSlug(raw string) string               { return rules.NormalizeSlug(raw) }
func BuildBranchName(threadSlug, childSlug string) string { return rules.BuildBranchName(threadSlug, childSlug) }

var (
	ErrInvalidRequest              = errors.New("threads: invalid request")
	ErrNotFound                    = errors.New("threads: not found")
	ErrDuplicateSlug               = errors.New("threads: thread slug already exists in project")
	ErrTaskAlreadyLinked           = errors.New("threads: task is already linked to another thread")
	ErrVersionConflict             = errors.New("threads: version conflict")
	ErrWorktreeUnavailable         = errors.New("threads: worktree is unavailable")
	ErrWorktreeFencingFailed       = errors.New("threads: worktree fencing check failed")
	ErrWorktreeAllocationBlocked   = errors.New("threads: worktree allocation blocked")
	ErrMergeBackConflict           = errors.New("threads: child worktree merge-back encountered conflicts")
	ErrMergeBackBlocked            = errors.New("threads: child worktree merge-back blocked")
	ErrDeletionRequiresConfirm     = errors.New("threads: worktree has uncommitted or unpushed changes; explicit human confirmation required")
	ErrDeletionBlocked             = errors.New("threads: worktree deletion blocked")
	ErrPRMergeForbidden            = errors.New("threads: PR merge requires an explicit human action and is forbidden for bots/MCP")
	ErrProjectPathNotFound         = errors.New("threads: project repository path not found")
	ErrNotGitRepository            = errors.New("threads: project directory is not a git repository")
	ErrRepositoryHasNoCommits      = errors.New("threads: the git repository has no commits yet")
	ErrGitFailed                   = errors.New("threads: git cannot read the project")
)

// Thread is a first-class Conduit work/conversation unit inside a project.
// A free thread starts lightweight without a Kanban card or required worktree;
// a task thread binds 1:1 to a Kanban card or external story and owns one main
// integration worktree/branch.
type Thread struct {
	ID                    string         `json:"id"`
	ProjectID             string         `json:"project_id"`
	Kind                  ThreadKind     `json:"kind"`
	Status                ThreadStatus   `json:"status"`
	Title                 string         `json:"title"`
	Slug                  string         `json:"slug"`
	IntegrationWorktreeID string         `json:"integration_worktree_id,omitempty"`
	BaseBranch            string         `json:"base_branch,omitempty"`
	LinkedTaskKind        LinkedTaskKind `json:"linked_task_kind,omitempty"`
	LinkedTaskID          string         `json:"linked_task_id,omitempty"`
	Version               int64          `json:"version"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
	PromotedAt            *time.Time     `json:"promoted_at,omitempty"`
	ArchivedAt            *time.Time     `json:"archived_at,omitempty"`
}

// WorktreeMetadata stores durable CON-8 ownership and merge-back conflict state
// keyed 1:1 to projectstate.WorktreeCache.ID without altering frozen v3 tables.
type WorktreeMetadata struct {
	WorktreeID      string     `json:"worktree_id"`
	ProjectID       string     `json:"project_id"`
	OwnerBotID      string     `json:"owner_bot_id,omitempty"`
	ConflictFiles   []string   `json:"conflict_files,omitempty"`
	ConflictMessage string     `json:"conflict_message,omitempty"`
	MergedIntoSHA   string     `json:"merged_into_sha,omitempty"`
	MergedAt        *time.Time `json:"merged_at,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// WorktreeView combines the durable WorktreeCache entry with CON-8 ownership
// and conflict metadata.
type WorktreeView struct {
	Worktree projectstate.WorktreeCache `json:"worktree"`
	Metadata *WorktreeMetadata          `json:"metadata,omitempty"`
}

// ThreadFilter scopes ThreadStore.ListThreads.
type ThreadFilter struct {
	ProjectID string
	Kind      ThreadKind
	Status    ThreadStatus
	Limit     int
}

// ProjectWorktreePolicy configures optional per-project worktree placement.
// Default layout is WorktreeLayoutConduitHome (~/.conduit/worktrees/<project>/<slug>).
type ProjectWorktreePolicy struct {
	LayoutMode    WorktreeLayoutMode `json:"layout_mode"`
	CustomBaseDir string             `json:"custom_base_dir,omitempty"`
}

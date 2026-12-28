// Package projectstate owns the domain identities, enumerations, byte bounds,
// pure policy rules, and repository ports for Conduit's extended local project
// state (CON-3 / spec 014): thread TODOs and handover checkpoints, Markdown
// notes, verification evidence, usage/quota telemetry, worktree/PR caches, and
// project cross-links.
//
// This package performs no I/O and has no SQL or storage dependencies.
package projectstate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"
)

// Byte bounds matching internal/storage/turso/schema; a test keeps them equal.
// Write paths measure text bounds after redaction (which can lengthen text) and
// refuse values above them rather than truncating.
const (
	MaxIdentityBytes      = 256
	MaxTimestampBytes     = 64
	MaxTextFieldBytes     = 4096
	MaxStoredContentBytes = 128 * 1024
	// MaxNoteSearchBytes bounds normalized note search text (title + "\n" +
	// content). Unicode lowercasing can expand byte length (e.g. İ -> i̇), so
	// DecideNoteWrite checks post-normalization UTF-8 bytes against this cap.
	MaxNoteSearchBytes = MaxTextFieldBytes + 1 + MaxStoredContentBytes
	// ContentHashBytes is the exact UTF-8 byte length of "sha256:" + 64
	// lowercase hexadecimal digits, matching internal/memory.ContentHash.
	ContentHashBytes = 71
)

// Sentinel errors returned by storage adapters and procedures. They never
// interpolate stored text values or IDs.
var (
	ErrNotFound                    = errors.New("project state record not found")
	ErrVersionConflict             = errors.New("project state record version conflict")
	ErrDuplicateSlug               = errors.New("project note slug already exists")
	ErrVerificationNotFound        = errors.New("referenced verification run not found in project")
	ErrParentWorktreeNotFound      = errors.New("referenced parent worktree not found in project")
	ErrWorktreeNotFound            = errors.New("referenced worktree not found in project")
	ErrWorktreeHasChildren         = errors.New("worktree cannot be deleted while child worktrees reference it")
	ErrInvalidRequest              = errors.New("invalid project state request")
	ErrSearchNormalizationMismatch = errors.New("note search text was normalized by another version")
)

const contentHashPrefix = "sha256:"

// ContentHash returns "sha256:" followed by 64 lowercase hexadecimal digits of
// the already redacted content, matching internal/memory.ContentHash.
func ContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return contentHashPrefix + hex.EncodeToString(sum[:])
}

// Actor identifies who recorded a project-state mutation.
type Actor string

const (
	ActorHuman  Actor = "human"
	ActorBot    Actor = "bot"
	ActorSystem Actor = "system"
)

func Actors() []Actor           { return []Actor{ActorHuman, ActorBot, ActorSystem} }
func ValidActor(a Actor) bool   { return slices.Contains(Actors(), a) }

// TodoStatus is the lifecycle state of a thread TODO item.
type TodoStatus string

const (
	TodoPending    TodoStatus = "pending"
	TodoInProgress TodoStatus = "in_progress"
	TodoBlocked    TodoStatus = "blocked"
	TodoDone       TodoStatus = "done"
	TodoCancelled  TodoStatus = "cancelled"
)

func TodoStatuses() []TodoStatus {
	return []TodoStatus{TodoPending, TodoInProgress, TodoBlocked, TodoDone, TodoCancelled}
}

func ValidTodoStatus(s TodoStatus) bool { return slices.Contains(TodoStatuses(), s) }

func (s TodoStatus) IsTerminal() bool { return s == TodoDone || s == TodoCancelled }

// VerificationKind categorizes a verification evidence record.
type VerificationKind string

const (
	VerificationBuild      VerificationKind = "build"
	VerificationTest       VerificationKind = "test"
	VerificationLint       VerificationKind = "lint"
	VerificationPlaywright VerificationKind = "playwright"
	VerificationCustom     VerificationKind = "custom"
)

func VerificationKinds() []VerificationKind {
	return []VerificationKind{VerificationBuild, VerificationTest, VerificationLint, VerificationPlaywright, VerificationCustom}
}

func ValidVerificationKind(k VerificationKind) bool { return slices.Contains(VerificationKinds(), k) }

// VerificationStatus is the outcome of a verification run.
type VerificationStatus string

const (
	VerificationPassed  VerificationStatus = "passed"
	VerificationFailed  VerificationStatus = "failed"
	VerificationError   VerificationStatus = "error"
	VerificationSkipped VerificationStatus = "skipped"
)

func VerificationStatuses() []VerificationStatus {
	return []VerificationStatus{VerificationPassed, VerificationFailed, VerificationError, VerificationSkipped}
}

func ValidVerificationStatus(s VerificationStatus) bool {
	return slices.Contains(VerificationStatuses(), s)
}

// TelemetryEventKind classifies a recorded usage/loop telemetry event.
type TelemetryEventKind string

const (
	TelemetryTurn        TelemetryEventKind = "turn"
	TelemetryToolCall    TelemetryEventKind = "tool_call"
	TelemetryBotHop      TelemetryEventKind = "bot_hop"
	TelemetryScheduleRun TelemetryEventKind = "schedule_run"
	TelemetryError       TelemetryEventKind = "error"
)

func TelemetryEventKinds() []TelemetryEventKind {
	return []TelemetryEventKind{TelemetryTurn, TelemetryToolCall, TelemetryBotHop, TelemetryScheduleRun, TelemetryError}
}

func ValidTelemetryEventKind(k TelemetryEventKind) bool {
	return slices.Contains(TelemetryEventKinds(), k)
}

// QuotaWindowKind selects a predefined or explicit UTC aggregation window for
// harness quota summaries.
type QuotaWindowKind string

const (
	QuotaWindowDay    QuotaWindowKind = "day"
	QuotaWindowMonth  QuotaWindowKind = "month"
	QuotaWindowCustom QuotaWindowKind = "custom"
)

func QuotaWindowKinds() []QuotaWindowKind {
	return []QuotaWindowKind{QuotaWindowDay, QuotaWindowMonth, QuotaWindowCustom}
}

func ValidQuotaWindowKind(k QuotaWindowKind) bool { return slices.Contains(QuotaWindowKinds(), k) }

// WorktreeRole distinguishes integration, parallel child, and automation
// worktrees (spec 017 / spec 021).
type WorktreeRole string

const (
	WorktreeIntegration WorktreeRole = "integration"
	WorktreeChild       WorktreeRole = "child"
	WorktreeAutomation  WorktreeRole = "automation"
)

func WorktreeRoles() []WorktreeRole {
	return []WorktreeRole{WorktreeIntegration, WorktreeChild, WorktreeAutomation}
}

func ValidWorktreeRole(r WorktreeRole) bool { return slices.Contains(WorktreeRoles(), r) }

// WorktreeAvailability records the last observed filesystem/git status of a
// cached worktree.
type WorktreeAvailability string

const (
	WorktreeAvailable WorktreeAvailability = "available"
	WorktreeMissing   WorktreeAvailability = "missing"
	WorktreeConflict  WorktreeAvailability = "conflict"
	WorktreeRemoved   WorktreeAvailability = "removed"
)

func WorktreeAvailabilities() []WorktreeAvailability {
	return []WorktreeAvailability{WorktreeAvailable, WorktreeMissing, WorktreeConflict, WorktreeRemoved}
}

func ValidWorktreeAvailability(a WorktreeAvailability) bool {
	return slices.Contains(WorktreeAvailabilities(), a)
}

// PRProvider names the Git host of a cached pull/merge request.
type PRProvider string

const (
	PRProviderGitHub PRProvider = "github"
	PRProviderGitLab PRProvider = "gitlab"
)

func PRProviders() []PRProvider          { return []PRProvider{PRProviderGitHub, PRProviderGitLab} }
func ValidPRProvider(p PRProvider) bool  { return slices.Contains(PRProviders(), p) }

// PRState mirrors the pull/merge request lifecycle (spec 017).
type PRState string

const (
	PRStateDraft  PRState = "draft"
	PRStateOpen   PRState = "open"
	PRStateMerged PRState = "merged"
	PRStateClosed PRState = "closed"
)

func PRStates() []PRState          { return []PRState{PRStateDraft, PRStateOpen, PRStateMerged, PRStateClosed} }
func ValidPRState(s PRState) bool  { return slices.Contains(PRStates(), s) }

// CIStatus summarizes CI checks on a cached pull/merge request.
type CIStatus string

const (
	CIUnknown CIStatus = "unknown"
	CIPending CIStatus = "pending"
	CIPassing CIStatus = "passing"
	CIFailing CIStatus = "failing"
)

func CIStatuses() []CIStatus         { return []CIStatus{CIUnknown, CIPending, CIPassing, CIFailing} }
func ValidCIStatus(s CIStatus) bool  { return slices.Contains(CIStatuses(), s) }

// LinkEntityKind names the endpoint types connectable via project cross-links.
type LinkEntityKind string

const (
	LinkKanbanCard      LinkEntityKind = "kanban_card"
	LinkThread          LinkEntityKind = "thread"
	LinkWorktree        LinkEntityKind = "worktree"
	LinkNote            LinkEntityKind = "note"
	LinkPR              LinkEntityKind = "pr"
	LinkExternalStory   LinkEntityKind = "external_story"
	LinkMemoryRecord    LinkEntityKind = "memory_record"
	LinkVerificationRun LinkEntityKind = "verification_run"
	LinkFile            LinkEntityKind = "file"
	LinkArtifact        LinkEntityKind = "artifact"
)

func LinkEntityKinds() []LinkEntityKind {
	return []LinkEntityKind{
		LinkKanbanCard, LinkThread, LinkWorktree, LinkNote, LinkPR,
		LinkExternalStory, LinkMemoryRecord, LinkVerificationRun, LinkFile, LinkArtifact,
	}
}

func ValidLinkEntityKind(k LinkEntityKind) bool { return slices.Contains(LinkEntityKinds(), k) }

// LinkRelation names the directed semantic relationship of a project cross-link.
type LinkRelation string

const (
	LinkTracks      LinkRelation = "tracks"
	LinkImplements  LinkRelation = "implements"
	LinkDocuments   LinkRelation = "documents"
	LinkVerifies    LinkRelation = "verifies"
	LinkReferences  LinkRelation = "references"
	LinkDerivedFrom LinkRelation = "derived_from"
)

func LinkRelations() []LinkRelation {
	return []LinkRelation{LinkTracks, LinkImplements, LinkDocuments, LinkVerifies, LinkReferences, LinkDerivedFrom}
}

func ValidLinkRelation(r LinkRelation) bool { return slices.Contains(LinkRelations(), r) }

// Todo is one internal task item scoped to a project thread.
type Todo struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	Ordinal                int64
	Title                  string
	Details                string
	Status                 TodoStatus
	OwnerBotID             string
	BlockerReason          string
	RedactionPolicyVersion string
	Version                int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
	CompletedAt            *time.Time
}

// Handover is an immutable handover checkpoint for resuming a thread across
// agents without re-reading the codebase.
type Handover struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	Sequence               int64
	AuthorActor            Actor
	AuthorID               string
	WorktreeID             string
	BranchName             string
	CommitSHA              string
	Summary                string
	CurrentState           string
	NextStep               string
	OpenRisks              string
	LastVerificationID     string
	RedactionPolicyVersion string
	CreatedAt              time.Time
}

// Note is a project-wide or thread-scoped Markdown note. An empty Content is
// stored as NULL on disk while ContentHash always hashes "" (empty string).
type Note struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	Slug                   string
	Title                  string
	Content                string
	ContentHash            string
	Pinned                 bool
	ArchivedAt             *time.Time
	AuthorActor            Actor
	AuthorID               string
	UpdatedByActor         Actor
	UpdatedByID            string
	RedactionPolicyVersion string
	Version                int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// VerificationRun records independent build/test/lint/Playwright evidence.
type VerificationRun struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	WorktreeID             string
	CommitSHA              string
	Kind                   VerificationKind
	Status                 VerificationStatus
	Command                string
	ExitCode               *int64
	DurationMS             int64
	Summary                string
	EvidenceRef            string
	RecordedByActor        Actor
	RecordedByID           string
	RedactionPolicyVersion string
	StartedAt              time.Time
	FinishedAt             time.Time
}

// TelemetryEvent records one usage, token, cost, hop, or error observation.
type TelemetryEvent struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	RunID                  string
	SessionID              string
	BotID                  string
	HarnessID              string
	ModelID                string
	EventKind              TelemetryEventKind
	InputTokens            int64
	OutputTokens           int64
	CacheReadTokens        int64
	CacheWriteTokens       int64
	CostMicroUSD           int64
	DurationMS             int64
	HopCount               int64
	ErrorCode              string
	ErrorSummary           string
	RedactionPolicyVersion string
	ObservedAt             time.Time
}

// HarnessQuotaSummary is aggregated telemetry usage per harness for a UTC window.
// Quota limits live outside Turso v3 in user/harness configuration (CON-11/12).
type HarnessQuotaSummary struct {
	HarnessID        string
	EventCount       int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostMicroUSD     int64
	DurationMS       int64
	HopCount         int64
	ErrorCount       int64
}

// WorktreeCache caches the local state of a project Git worktree.
type WorktreeCache struct {
	ID               string
	ProjectID        string
	ThreadID         string
	ParentWorktreeID string
	Role             WorktreeRole
	CanonicalPath    string
	BranchName       string
	BaseBranch       string
	HeadCommitSHA    string
	Dirty            bool
	Availability     WorktreeAvailability
	Version          int64
	SyncedAt         time.Time
}

// PullRequestCache caches GitHub/GitLab PR/MR metadata and CI status.
type PullRequestCache struct {
	ID                     string
	ProjectID              string
	ThreadID               string
	WorktreeID             string
	Provider               PRProvider
	ExternalID             string
	URL                    string
	Title                  string
	HeadBranch             string
	BaseBranch             string
	State                  PRState
	CIStatus               CIStatus
	HasMergeConflicts      bool
	UnresolvedReviewCount  int64
	RedactionPolicyVersion string
	Version                int64
	SyncedAt               time.Time
}

// CrossLink is a directed relationship between two entities in one project.
type CrossLink struct {
	ID             string
	ProjectID      string
	FromKind       LinkEntityKind
	FromID         string
	ToKind         LinkEntityKind
	ToID           string
	Relation       LinkRelation
	CreatedByActor Actor
	CreatedByID    string
	CreatedAt      time.Time
}

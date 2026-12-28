package projectstate

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

func validIdentity(value string) bool {
	return len(value) >= 1 && len(value) <= MaxIdentityBytes
}

func validOptionalIdentity(value string) bool {
	return value == "" || len(value) <= MaxIdentityBytes
}

func validTextField(value string) bool {
	return len(value) >= 1 && len(value) <= MaxTextFieldBytes
}

func validOptionalTextField(value string) bool {
	return value == "" || len(value) <= MaxTextFieldBytes
}

func validStoredContent(value string) bool {
	return len(value) >= 1 && len(value) <= MaxStoredContentBytes
}

func validOptionalStoredContent(value string) bool {
	return value == "" || len(value) <= MaxStoredContentBytes
}

func validSlug(slug string) bool {
	if !validIdentity(slug) {
		return false
	}
	for _, r := range slug {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// TodoWriteKind classifies DecideTodoWrite's decision.
type TodoWriteKind string

const (
	TodoWriteAllowed         TodoWriteKind = "allowed"
	TodoWriteVersionConflict TodoWriteKind = "version_conflict"
	TodoWriteRejected        TodoWriteKind = "rejected"
)

type TodoWriteFacts struct {
	IsUpdate        bool
	ExistingFound   bool
	ExistingVersion int64
	ExpectedVersion int64
	ProjectID       string
	ThreadID        string
	Ordinal         int64
	Title           string
	Details         string
	Status          TodoStatus
	OwnerBotID      string
	BlockerReason   string
	PolicyVersion   string
	Now             time.Time
}

type TodoWriteDecision struct {
	Kind   TodoWriteKind
	Reason string
}

// DecideTodoWrite validates a thread TODO create or update after redaction.
func DecideTodoWrite(f TodoWriteFacts) TodoWriteDecision {
	if f.IsUpdate {
		if !f.ExistingFound {
			return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "todo does not exist in project"}
		}
		if f.ExpectedVersion < 1 || f.ExpectedVersion != f.ExistingVersion {
			return TodoWriteDecision{Kind: TodoWriteVersionConflict, Reason: "todo version does not match expected version"}
		}
	}
	switch {
	case f.Now.IsZero():
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "timestamp is required"}
	case !validIdentity(f.ProjectID):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validIdentity(f.ThreadID):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "thread_id must be between 1 and 256 bytes"}
	case f.Ordinal < 0:
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "ordinal must be non-negative"}
	case !validTextField(f.Title):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "title must be between 1 and 4096 bytes after redaction"}
	case !validOptionalStoredContent(f.Details):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "details exceeds 128 KiB after redaction"}
	case !ValidTodoStatus(f.Status):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "unknown todo status"}
	case !validOptionalIdentity(f.OwnerBotID):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "owner_bot_id exceeds 256 bytes"}
	case f.Status == TodoBlocked && !validTextField(f.BlockerReason):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "blocked todo requires blocker_reason between 1 and 4096 bytes"}
	case f.Status != TodoBlocked && f.BlockerReason != "":
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "blocker_reason is only allowed when status is blocked"}
	case !validIdentity(f.PolicyVersion):
		return TodoWriteDecision{Kind: TodoWriteRejected, Reason: "redaction policy version is required"}
	default:
		return TodoWriteDecision{Kind: TodoWriteAllowed, Reason: "todo write satisfies bounds and invariants"}
	}
}

// TodoReorderKind classifies DecideTodoReorder's decision.
type TodoReorderKind string

const (
	TodoReorderAllowed  TodoReorderKind = "allowed"
	TodoReorderRejected TodoReorderKind = "rejected"
)

type TodoReorderFacts struct {
	ProjectID  string
	ThreadID   string
	OrderedIDs []string
	Now        time.Time
}

type TodoReorderDecision struct {
	Kind   TodoReorderKind
	Reason string
}

// DecideTodoReorder validates a deterministic reorder request for a thread's
// TODO list. Duplicate or empty IDs are rejected before storage writes.
func DecideTodoReorder(f TodoReorderFacts) TodoReorderDecision {
	switch {
	case f.Now.IsZero():
		return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "timestamp is required"}
	case !validIdentity(f.ProjectID):
		return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validIdentity(f.ThreadID):
		return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "thread_id must be between 1 and 256 bytes"}
	case len(f.OrderedIDs) == 0:
		return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "ordered_ids must not be empty"}
	}
	seen := make(map[string]bool, len(f.OrderedIDs))
	for _, id := range f.OrderedIDs {
		if !validIdentity(id) {
			return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "each todo id must be between 1 and 256 bytes"}
		}
		if seen[id] {
			return TodoReorderDecision{Kind: TodoReorderRejected, Reason: "ordered_ids contains duplicate todo id"}
		}
		seen[id] = true
	}
	return TodoReorderDecision{Kind: TodoReorderAllowed, Reason: "todo reorder request is valid"}
}

// HandoverWriteKind classifies DecideHandoverWrite's decision.
type HandoverWriteKind string

const (
	HandoverWriteAllowed             HandoverWriteKind = "allowed"
	HandoverWriteVerificationMissing HandoverWriteKind = "verification_missing"
	HandoverWriteRejected            HandoverWriteKind = "rejected"
)

type HandoverWriteFacts struct {
	ProjectID          string
	ThreadID           string
	AuthorActor        Actor
	AuthorID           string
	WorktreeID         string
	BranchName         string
	CommitSHA          string
	Summary            string
	CurrentState       string
	NextStep           string
	OpenRisks          string
	LastVerificationID string
	VerificationFound  bool
	PolicyVersion      string
	Now                time.Time
}

type HandoverWriteDecision struct {
	Kind   HandoverWriteKind
	Reason string
}

// DecideHandoverWrite validates a handover checkpoint after redaction.
func DecideHandoverWrite(f HandoverWriteFacts) HandoverWriteDecision {
	switch {
	case f.Now.IsZero():
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "timestamp is required"}
	case !validIdentity(f.ProjectID):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validIdentity(f.ThreadID):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "thread_id must be between 1 and 256 bytes"}
	case !ValidActor(f.AuthorActor):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "unknown author actor"}
	case !validIdentity(f.AuthorID):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "author_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.WorktreeID):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "worktree_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.BranchName):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "branch_name exceeds 256 bytes"}
	case !validOptionalIdentity(f.CommitSHA):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "commit_sha exceeds 256 bytes"}
	case !validStoredContent(f.Summary):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "summary must be between 1 and 128 KiB after redaction"}
	case !validStoredContent(f.CurrentState):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "current_state must be between 1 and 128 KiB after redaction"}
	case !validTextField(f.NextStep):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "next_step must be between 1 and 4096 bytes after redaction"}
	case !validOptionalStoredContent(f.OpenRisks):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "open_risks exceeds 128 KiB after redaction"}
	case !validOptionalIdentity(f.LastVerificationID):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "last_verification_id exceeds 256 bytes"}
	case f.LastVerificationID != "" && !f.VerificationFound:
		return HandoverWriteDecision{Kind: HandoverWriteVerificationMissing, Reason: "referenced verification run does not exist in project"}
	case !validIdentity(f.PolicyVersion):
		return HandoverWriteDecision{Kind: HandoverWriteRejected, Reason: "redaction policy version is required"}
	default:
		return HandoverWriteDecision{Kind: HandoverWriteAllowed, Reason: "handover checkpoint satisfies bounds and invariants"}
	}
}

// NoteWriteKind classifies DecideNoteWrite's decision.
type NoteWriteKind string

const (
	NoteWriteAllowed         NoteWriteKind = "allowed"
	NoteWriteVersionConflict NoteWriteKind = "version_conflict"
	NoteWriteRejected        NoteWriteKind = "rejected"
)

type NoteWriteFacts struct {
	IsUpdate        bool
	ExistingFound   bool
	ExistingVersion int64
	ExpectedVersion int64
	ProjectID       string
	ThreadID        string
	Slug            string
	Title           string
	Content         string
	// SearchTextBytes is the post-normalization UTF-8 byte length of the
	// note's search text as storage will write it.
	SearchTextBytes int64
	Actor           Actor
	ActorID         string
	PolicyVersion   string
	Now             time.Time
}

type NoteWriteDecision struct {
	Kind   NoteWriteKind
	Reason string
}

// DecideNoteWrite validates a Markdown note create or update after redaction.
// SearchTextBytes is measured after Unicode lowercasing so characters whose
// lowercase form expands in UTF-8 (e.g. İ -> i̇) are refused cleanly instead of
// hitting raw database CHECK constraints.
func DecideNoteWrite(f NoteWriteFacts) NoteWriteDecision {
	if f.IsUpdate {
		if !f.ExistingFound {
			return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "note does not exist in project"}
		}
		if f.ExpectedVersion < 1 || f.ExpectedVersion != f.ExistingVersion {
			return NoteWriteDecision{Kind: NoteWriteVersionConflict, Reason: "note version does not match expected version"}
		}
	}
	switch {
	case f.Now.IsZero():
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "timestamp is required"}
	case !validIdentity(f.ProjectID):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ThreadID):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "thread_id exceeds 256 bytes"}
	case !validSlug(f.Slug):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "slug must be 1..256 bytes without whitespace or control characters"}
	case !validTextField(f.Title):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "title must be between 1 and 4096 bytes after redaction"}
	case !validOptionalStoredContent(f.Content):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "content exceeds 128 KiB after redaction"}
	case f.SearchTextBytes < 1 || f.SearchTextBytes > MaxNoteSearchBytes:
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "normalized search_text must be between 1 and 135169 UTF-8 bytes"}
	case !ValidActor(f.Actor):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "unknown note actor"}
	case !validIdentity(f.ActorID):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "actor_id must be between 1 and 256 bytes"}
	case !validIdentity(f.PolicyVersion):
		return NoteWriteDecision{Kind: NoteWriteRejected, Reason: "redaction policy version is required"}
	default:
		return NoteWriteDecision{Kind: NoteWriteAllowed, Reason: "note write satisfies bounds and invariants"}
	}
}

// VerificationWriteKind classifies DecideVerificationWrite's decision.
type VerificationWriteKind string

const (
	VerificationWriteAllowed  VerificationWriteKind = "allowed"
	VerificationWriteRejected VerificationWriteKind = "rejected"
)

type VerificationWriteFacts struct {
	ProjectID       string
	ThreadID        string
	WorktreeID      string
	CommitSHA       string
	Kind            VerificationKind
	Status          VerificationStatus
	Command         string
	ExitCode        *int64
	DurationMS      int64
	Summary         string
	EvidenceRef     string
	RecordedByActor Actor
	RecordedByID    string
	PolicyVersion   string
	StartedAt       time.Time
	FinishedAt      time.Time
}

type VerificationWriteDecision struct {
	Kind   VerificationWriteKind
	Reason string
}

// DecideVerificationWrite validates a verification run after redaction.
// Its 4-arm status/exit_code policy mirrors verification_runs's SQL CHECK.
func DecideVerificationWrite(f VerificationWriteFacts) VerificationWriteDecision {
	switch {
	case f.StartedAt.IsZero() || f.FinishedAt.IsZero():
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "started_at and finished_at are required"}
	case f.FinishedAt.Before(f.StartedAt):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "finished_at must not precede started_at"}
	case !validIdentity(f.ProjectID):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ThreadID):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "thread_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.WorktreeID):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "worktree_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.CommitSHA):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "commit_sha exceeds 256 bytes"}
	case !ValidVerificationKind(f.Kind):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "unknown verification kind"}
	case !ValidVerificationStatus(f.Status):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "unknown verification status"}
	case !validVerificationExitCode(f.Status, f.ExitCode):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "exit_code does not match verification status"}
	case !validTextField(f.Command):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "command must be between 1 and 4096 bytes after redaction"}
	case f.DurationMS < 0:
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "duration_ms must be non-negative"}
	case !validStoredContent(f.Summary):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "summary must be between 1 and 128 KiB after redaction"}
	case !validOptionalTextField(f.EvidenceRef):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "evidence_ref exceeds 4096 bytes after redaction"}
	case !ValidActor(f.RecordedByActor):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "unknown recorder actor"}
	case !validIdentity(f.RecordedByID):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "recorded_by_id must be between 1 and 256 bytes"}
	case !validIdentity(f.PolicyVersion):
		return VerificationWriteDecision{Kind: VerificationWriteRejected, Reason: "redaction policy version is required"}
	default:
		return VerificationWriteDecision{Kind: VerificationWriteAllowed, Reason: "verification run satisfies bounds and invariants"}
	}
}

func validVerificationExitCode(status VerificationStatus, code *int64) bool {
	switch status {
	case VerificationPassed:
		return code != nil && *code == 0
	case VerificationFailed:
		return code != nil && *code != 0
	case VerificationSkipped:
		return code == nil
	case VerificationError:
		return code == nil || *code != 0
	default:
		return false
	}
}

// TelemetryWriteKind classifies DecideTelemetryWrite's decision.
type TelemetryWriteKind string

const (
	TelemetryWriteAllowed  TelemetryWriteKind = "allowed"
	TelemetryWriteRejected TelemetryWriteKind = "rejected"
)

type TelemetryWriteFacts struct {
	ProjectID        string
	ThreadID         string
	RunID            string
	SessionID        string
	BotID            string
	HarnessID        string
	ModelID          string
	EventKind        TelemetryEventKind
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostMicroUSD     int64
	DurationMS       int64
	HopCount         int64
	ErrorCode        string
	ErrorSummary     string
	PolicyVersion    string
	ObservedAt       time.Time
}

type TelemetryWriteDecision struct {
	Kind   TelemetryWriteKind
	Reason string
}

// DecideTelemetryWrite validates a telemetry event after redacting error_summary.
func DecideTelemetryWrite(f TelemetryWriteFacts) TelemetryWriteDecision {
	switch {
	case f.ObservedAt.IsZero():
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "observed_at is required"}
	case !validIdentity(f.ProjectID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ThreadID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "thread_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.RunID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "run_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.SessionID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "session_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.BotID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "bot_id exceeds 256 bytes"}
	case !validIdentity(f.HarnessID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "harness_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ModelID):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "model_id exceeds 256 bytes"}
	case !ValidTelemetryEventKind(f.EventKind):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "unknown telemetry event kind"}
	case f.InputTokens < 0 || f.OutputTokens < 0 || f.CacheReadTokens < 0 || f.CacheWriteTokens < 0:
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "token counts must be non-negative"}
	case f.CostMicroUSD < 0 || f.DurationMS < 0 || f.HopCount < 0:
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "cost_micro_usd, duration_ms, and hop_count must be non-negative"}
	case !validOptionalIdentity(f.ErrorCode):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "error_code exceeds 256 bytes"}
	case !validOptionalTextField(f.ErrorSummary):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "error_summary exceeds 4096 bytes after redaction"}
	case f.EventKind == TelemetryError && f.ErrorCode == "":
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "error event requires error_code"}
	case f.ErrorSummary != "" && f.ErrorCode == "":
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "error_summary requires error_code"}
	case !validIdentity(f.PolicyVersion):
		return TelemetryWriteDecision{Kind: TelemetryWriteRejected, Reason: "redaction policy version is required"}
	default:
		return TelemetryWriteDecision{Kind: TelemetryWriteAllowed, Reason: "telemetry event satisfies bounds and invariants"}
	}
}

// QuotaWindowKindDecision classifies DecideQuotaWindow's decision.
type QuotaWindowDecisionKind string

const (
	QuotaWindowValid   QuotaWindowDecisionKind = "valid"
	QuotaWindowInvalid QuotaWindowDecisionKind = "invalid"
)

type QuotaWindowFacts struct {
	Kind  QuotaWindowKind
	Now   time.Time
	Since time.Time
	Until time.Time
}

type QuotaWindowDecision struct {
	Kind   QuotaWindowDecisionKind
	Since  time.Time
	Until  time.Time
	Reason string
}

// DecideQuotaWindow resolves a QuotaWindowKind into a concrete UTC half-open
// interval [Since, Until).
func DecideQuotaWindow(f QuotaWindowFacts) QuotaWindowDecision {
	switch f.Kind {
	case QuotaWindowDay:
		if f.Now.IsZero() {
			return QuotaWindowDecision{Kind: QuotaWindowInvalid, Reason: "reference time is required for day window"}
		}
		utc := f.Now.UTC()
		start := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
		return QuotaWindowDecision{Kind: QuotaWindowValid, Since: start, Until: start.AddDate(0, 0, 1), Reason: "UTC calendar day window"}
	case QuotaWindowMonth:
		if f.Now.IsZero() {
			return QuotaWindowDecision{Kind: QuotaWindowInvalid, Reason: "reference time is required for month window"}
		}
		utc := f.Now.UTC()
		start := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
		return QuotaWindowDecision{Kind: QuotaWindowValid, Since: start, Until: start.AddDate(0, 1, 0), Reason: "UTC calendar month window"}
	case QuotaWindowCustom:
		if f.Since.IsZero() || f.Until.IsZero() {
			return QuotaWindowDecision{Kind: QuotaWindowInvalid, Reason: "custom window requires both since and until"}
		}
		since, until := f.Since.UTC(), f.Until.UTC()
		if !until.After(since) {
			return QuotaWindowDecision{Kind: QuotaWindowInvalid, Reason: "custom window until must be strictly after since"}
		}
		return QuotaWindowDecision{Kind: QuotaWindowValid, Since: since, Until: until, Reason: "custom UTC half-open window"}
	default:
		return QuotaWindowDecision{Kind: QuotaWindowInvalid, Reason: "unknown quota window kind"}
	}
}

// WorktreeCacheWriteKind classifies DecideWorktreeCacheWrite's decision.
type WorktreeCacheWriteKind string

const (
	WorktreeCacheInsert          WorktreeCacheWriteKind = "insert"
	WorktreeCacheUpdateInPlace   WorktreeCacheWriteKind = "update_in_place"
	WorktreeCacheVersionConflict WorktreeCacheWriteKind = "version_conflict"
	WorktreeCacheParentMissing   WorktreeCacheWriteKind = "parent_missing"
	WorktreeCacheRejected        WorktreeCacheWriteKind = "rejected"
)

type WorktreeCacheWriteFacts struct {
	ExistingFound    bool
	ExistingID       string
	ExistingVersion  int64
	ExpectedVersion  int64 // 0 skips optimistic version check during sync upsert
	ProjectID        string
	ThreadID         string
	ParentWorktreeID string
	ParentFound      bool
	Role             WorktreeRole
	CanonicalPath    string
	BranchName       string
	BaseBranch       string
	HeadCommitSHA    string
	Availability     WorktreeAvailability
	SyncedAt         time.Time
}

type WorktreeCacheWriteDecision struct {
	Kind   WorktreeCacheWriteKind
	Reason string
}

// DecideWorktreeCacheWrite enforces update-in-place semantics preserving the
// existing worktree ID under UNIQUE(project_id, canonical_path) so foreign keys
// from pull_request_cache and child worktrees never break.
func DecideWorktreeCacheWrite(f WorktreeCacheWriteFacts) WorktreeCacheWriteDecision {
	switch {
	case f.SyncedAt.IsZero():
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "synced_at is required"}
	case !validIdentity(f.ProjectID):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ThreadID):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "thread_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.ParentWorktreeID):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "parent_worktree_id exceeds 256 bytes"}
	case !ValidWorktreeRole(f.Role):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "unknown worktree role"}
	case f.Role == WorktreeChild && f.ParentWorktreeID == "":
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "child worktree requires parent_worktree_id"}
	case f.ExistingFound && f.ParentWorktreeID != "" && f.ParentWorktreeID == f.ExistingID:
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "worktree cannot be its own parent"}
	case !validTextField(f.CanonicalPath):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "canonical_path must be between 1 and 4096 bytes"}
	case !validIdentity(f.BranchName):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "branch_name must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.BaseBranch):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "base_branch exceeds 256 bytes"}
	case !validOptionalIdentity(f.HeadCommitSHA):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "head_commit_sha exceeds 256 bytes"}
	case !ValidWorktreeAvailability(f.Availability):
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheRejected, Reason: "unknown worktree availability"}
	case f.ParentWorktreeID != "" && !f.ParentFound:
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheParentMissing, Reason: "parent_worktree_id does not exist in project"}
	}
	if f.ExistingFound {
		if f.ExpectedVersion > 0 && f.ExpectedVersion != f.ExistingVersion {
			return WorktreeCacheWriteDecision{Kind: WorktreeCacheVersionConflict, Reason: "worktree version does not match expected version"}
		}
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheUpdateInPlace, Reason: "existing worktree at canonical_path is updated in place preserving id"}
	}
	if f.ExpectedVersion > 0 {
		return WorktreeCacheWriteDecision{Kind: WorktreeCacheVersionConflict, Reason: "expected_version supplied for absent worktree"}
	}
	return WorktreeCacheWriteDecision{Kind: WorktreeCacheInsert, Reason: "new worktree cache row can be inserted"}
}

// WorktreeDeleteKind classifies DecideWorktreeDelete's decision.
type WorktreeDeleteKind string

const (
	WorktreeDeleteAllowed     WorktreeDeleteKind = "allowed"
	WorktreeDeleteNotFound    WorktreeDeleteKind = "not_found"
	WorktreeDeleteHasChildren WorktreeDeleteKind = "has_children"
	WorktreeDeleteRejected    WorktreeDeleteKind = "rejected"
)

type WorktreeDeleteFacts struct {
	ProjectID  string
	WorktreeID string
	Found      bool
	ChildCount int64
}

type WorktreeDeleteDecision struct {
	Kind   WorktreeDeleteKind
	Reason string
}

// DecideWorktreeDelete refuses deleting a parent worktree while child worktrees
// still reference it. When allowed, storage clears pull_request_cache.worktree_id
// in the same transaction before deleting the worktree row.
func DecideWorktreeDelete(f WorktreeDeleteFacts) WorktreeDeleteDecision {
	switch {
	case !validIdentity(f.ProjectID) || !validIdentity(f.WorktreeID):
		return WorktreeDeleteDecision{Kind: WorktreeDeleteRejected, Reason: "project_id and worktree_id are required"}
	case f.ChildCount < 0:
		return WorktreeDeleteDecision{Kind: WorktreeDeleteRejected, Reason: "child count must be non-negative"}
	case !f.Found:
		return WorktreeDeleteDecision{Kind: WorktreeDeleteNotFound, Reason: "worktree does not exist in project"}
	case f.ChildCount > 0:
		return WorktreeDeleteDecision{Kind: WorktreeDeleteHasChildren, Reason: "worktree still has child worktrees referencing it"}
	default:
		return WorktreeDeleteDecision{Kind: WorktreeDeleteAllowed, Reason: "worktree has no children and can be deleted after detaching pull requests"}
	}
}

// ErrInvalidPRURL reports a pull request URL that cannot be normalized to a
// clean http/https scheme://host/path link.
var ErrInvalidPRURL = errors.New("pull request url must be a valid http or https url with host")

// SanitizePRURL parses raw and strips userinfo, query parameters, and fragment
// so stored PR links remain openable without leaking credentials or query
// tokens (CON-3 / spec 020 AC1).
func SanitizePRURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidPRURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidPRURL, err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return "", ErrInvalidPRURL
	}
	clean := url.URL{
		Scheme: scheme,
		Host:   parsed.Host,
		Path:   parsed.Path,
	}
	return clean.String(), nil
}

// PRCacheWriteKind classifies DecidePRCacheWrite's decision.
type PRCacheWriteKind string

const (
	PRCacheInsert          PRCacheWriteKind = "insert"
	PRCacheUpdateInPlace   PRCacheWriteKind = "update_in_place"
	PRCacheVersionConflict PRCacheWriteKind = "version_conflict"
	PRCacheWorktreeMissing PRCacheWriteKind = "worktree_missing"
	PRCacheRejected        PRCacheWriteKind = "rejected"
)

type PRCacheWriteFacts struct {
	ExistingFound         bool
	ExistingVersion       int64
	ExpectedVersion       int64 // 0 skips optimistic version check during sync upsert
	ProjectID             string
	ThreadID              string
	WorktreeID            string
	WorktreeFound         bool
	Provider              PRProvider
	ExternalID            string
	SanitizedURL          string
	URLHasRedactionHits   bool
	Title                 string
	HeadBranch            string
	BaseBranch            string
	State                 PRState
	CIStatus              CIStatus
	UnresolvedReviewCount int64
	PolicyVersion         string
	SyncedAt              time.Time
}

type PRCacheWriteDecision struct {
	Kind   PRCacheWriteKind
	Reason string
}

// DecidePRCacheWrite validates a cached PR/MR write after URL sanitization and
// title redaction.
func DecidePRCacheWrite(f PRCacheWriteFacts) PRCacheWriteDecision {
	switch {
	case f.SyncedAt.IsZero():
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "synced_at is required"}
	case !validIdentity(f.ProjectID):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !validOptionalIdentity(f.ThreadID):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "thread_id exceeds 256 bytes"}
	case !validOptionalIdentity(f.WorktreeID):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "worktree_id exceeds 256 bytes"}
	case !ValidPRProvider(f.Provider):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "unknown pull request provider"}
	case !validIdentity(f.ExternalID):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "external_id must be between 1 and 256 bytes"}
	case !validTextField(f.SanitizedURL):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "sanitized url must be between 1 and 4096 bytes"}
	case f.URLHasRedactionHits:
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "sanitized pull request url still contains secret-shaped token"}
	case !validTextField(f.Title):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "title must be between 1 and 4096 bytes after redaction"}
	case !validIdentity(f.HeadBranch) || !validIdentity(f.BaseBranch):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "head_branch and base_branch must be between 1 and 256 bytes"}
	case !ValidPRState(f.State):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "unknown pull request state"}
	case !ValidCIStatus(f.CIStatus):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "unknown CI status"}
	case f.UnresolvedReviewCount < 0:
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "unresolved_review_count must be non-negative"}
	case !validIdentity(f.PolicyVersion):
		return PRCacheWriteDecision{Kind: PRCacheRejected, Reason: "redaction policy version is required"}
	case f.WorktreeID != "" && !f.WorktreeFound:
		return PRCacheWriteDecision{Kind: PRCacheWorktreeMissing, Reason: "referenced worktree does not exist in project"}
	}
	if f.ExistingFound {
		if f.ExpectedVersion > 0 && f.ExpectedVersion != f.ExistingVersion {
			return PRCacheWriteDecision{Kind: PRCacheVersionConflict, Reason: "pull request version does not match expected version"}
		}
		return PRCacheWriteDecision{Kind: PRCacheUpdateInPlace, Reason: "existing pull request is updated in place preserving id"}
	}
	if f.ExpectedVersion > 0 {
		return PRCacheWriteDecision{Kind: PRCacheVersionConflict, Reason: "expected_version supplied for absent pull request"}
	}
	return PRCacheWriteDecision{Kind: PRCacheInsert, Reason: "new pull request cache row can be inserted"}
}

// CrossLinkWriteKind classifies DecideCrossLinkWrite's decision.
type CrossLinkWriteKind string

const (
	CrossLinkAllowed  CrossLinkWriteKind = "allowed"
	CrossLinkRejected CrossLinkWriteKind = "rejected"
)

type CrossLinkWriteFacts struct {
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

type CrossLinkWriteDecision struct {
	Kind   CrossLinkWriteKind
	Reason string
}

// DecideCrossLinkWrite validates a directed cross-link within one project.
func DecideCrossLinkWrite(f CrossLinkWriteFacts) CrossLinkWriteDecision {
	switch {
	case f.CreatedAt.IsZero():
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "created_at is required"}
	case !validIdentity(f.ProjectID):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "project_id must be between 1 and 256 bytes"}
	case !ValidLinkEntityKind(f.FromKind) || !ValidLinkEntityKind(f.ToKind):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "unknown cross-link entity kind"}
	case !validIdentity(f.FromID) || !validIdentity(f.ToID):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "from_id and to_id must be between 1 and 256 bytes"}
	case f.FromKind == f.ToKind && f.FromID == f.ToID:
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "entity cannot link to itself"}
	case !ValidLinkRelation(f.Relation):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "unknown cross-link relation"}
	case !ValidActor(f.CreatedByActor):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "unknown cross-link creator actor"}
	case !validIdentity(f.CreatedByID):
		return CrossLinkWriteDecision{Kind: CrossLinkRejected, Reason: "created_by_id must be between 1 and 256 bytes"}
	default:
		return CrossLinkWriteDecision{Kind: CrossLinkAllowed, Reason: "cross-link satisfies bounds and invariants"}
	}
}

// RetentionDecisionKind classifies DecideRetentionCutoff's decision.
type RetentionDecisionKind string

const (
	RetentionAllowed  RetentionDecisionKind = "allowed"
	RetentionRejected RetentionDecisionKind = "rejected"
)

type RetentionFacts struct {
	ProjectID string // optional; empty means across all projects
	Now       time.Time
	Retention time.Duration
}

type RetentionDecision struct {
	Kind   RetentionDecisionKind
	Cutoff time.Time
	Reason string
}

// DecideRetentionCutoff computes the UTC pruning cutoff for append-only
// telemetry and verification logs.
func DecideRetentionCutoff(f RetentionFacts) RetentionDecision {
	switch {
	case !validOptionalIdentity(f.ProjectID):
		return RetentionDecision{Kind: RetentionRejected, Reason: "project_id exceeds 256 bytes"}
	case f.Now.IsZero():
		return RetentionDecision{Kind: RetentionRejected, Reason: "reference time is required"}
	case f.Retention <= 0:
		return RetentionDecision{Kind: RetentionRejected, Reason: "retention duration must be positive"}
	default:
		return RetentionDecision{Kind: RetentionAllowed, Cutoff: f.Now.UTC().Add(-f.Retention), Reason: "retention cutoff computed in UTC"}
	}
}

// ValidTodoStatusesCheck reports whether all statuses are distinct and valid.
func ValidTodoStatusesCheck(statuses []TodoStatus) bool {
	return !slices.ContainsFunc(statuses, func(s TodoStatus) bool { return !ValidTodoStatus(s) })
}

package projectstate

import (
	"context"
	"time"
)

// TodoFilter restricts TodoStore.ListByThread.
type TodoFilter struct {
	Statuses []TodoStatus
}

// TodoStore persists thread TODO items.
type TodoStore interface {
	Create(ctx context.Context, todo Todo) (Todo, error)
	// Update updates a TODO item guarded by expectedVersion and bumps version.
	Update(ctx context.Context, todo Todo, expectedVersion int64) (Todo, error)
	// ReorderByThread atomically sets ordinals 0..len(orderedIDs)-1 and bumps
	// version for each listed item in the thread. Fails with ErrNotFound if any
	// listed ID does not exist in (projectID, threadID).
	ReorderByThread(ctx context.Context, projectID, threadID string, orderedIDs []string, updatedAt time.Time) error
	// Get returns one TODO item in the project, or ErrNotFound.
	Get(ctx context.Context, projectID, id string) (Todo, error)
	// ListByThread returns TODO items ordered deterministically by
	// (ordinal ASC, created_at ASC, id ASC).
	ListByThread(ctx context.Context, projectID, threadID string, filter TodoFilter) ([]Todo, error)
	Delete(ctx context.Context, projectID, id string) error
}

// HandoverStore persists append-only handover checkpoints per thread.
type HandoverStore interface {
	// Append assigns the next monotonic sequence per (project_id, thread_id)
	// atomically under the write lock. When LastVerificationID is set, it
	// verifies the referenced verification run exists in the same project
	// before inserting and returns ErrVerificationNotFound otherwise.
	Append(ctx context.Context, handover Handover) (Handover, error)
	// GetLatest returns the highest-sequence handover checkpoint for the thread,
	// or ErrNotFound.
	GetLatest(ctx context.Context, projectID, threadID string) (Handover, error)
	// ListByThread returns checkpoints ordered newest-first (sequence DESC).
	ListByThread(ctx context.Context, projectID, threadID string, limit int) ([]Handover, error)
}

// NoteFilter restricts NoteStore.List.
type NoteFilter struct {
	ProjectID       string
	ThreadID        string
	OnlyProjectWide bool
	IncludeArchived bool
	Limit           int
}

// NoteSearchQuery describes a bounded Unicode case-insensitive note search.
type NoteSearchQuery struct {
	ProjectID       string
	Text            string
	IncludeArchived bool
	ScanLimit       int
}

// NoteSearchHit pairs a matched note with the number of distinct query terms
// found in its normalized search text.
type NoteSearchHit struct {
	Note         Note
	MatchedTerms int
}

// NoteSearchResult reports matches from NoteStore.Search.
type NoteSearchResult struct {
	QueryTerms   int
	Hits         []NoteSearchHit
	LimitReached bool
}

// NoteStore persists project and thread Markdown notes.
type NoteStore interface {
	// NoteSearchTextBytes returns the post-normalization UTF-8 byte length that
	// storage will write for search_text given redacted title and content.
	// It performs no I/O.
	NoteSearchTextBytes(title, content string) int64
	Create(ctx context.Context, note Note) (Note, error)
	// Update updates a note guarded by expectedVersion and bumps version.
	Update(ctx context.Context, note Note, expectedVersion int64) (Note, error)
	GetByID(ctx context.Context, projectID, id string) (Note, error)
	GetBySlug(ctx context.Context, projectID, slug string) (Note, error)
	List(ctx context.Context, filter NoteFilter) ([]Note, error)
	Search(ctx context.Context, query NoteSearchQuery) (NoteSearchResult, error)
}

// VerificationFilter restricts VerificationStore.List.
type VerificationFilter struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
	CommitSHA  string
	Kind       VerificationKind
	Status     VerificationStatus
	Limit      int
}

// VerificationStore persists independent verification evidence runs.
type VerificationStore interface {
	Record(ctx context.Context, run VerificationRun) (VerificationRun, error)
	GetByID(ctx context.Context, projectID, id string) (VerificationRun, error)
	List(ctx context.Context, filter VerificationFilter) ([]VerificationRun, error)
	// PruneBefore deletes runs with finished_at < cutoff (optionally scoped to
	// projectID) that are not referenced by thread_handovers.last_verification_id.
	PruneBefore(ctx context.Context, projectID string, cutoff time.Time) (int64, error)
}

// TelemetryFilter restricts TelemetryStore.List.
type TelemetryFilter struct {
	ProjectID string
	ThreadID  string
	HarnessID string
	BotID     string
	EventKind TelemetryEventKind
	Since     *time.Time
	Until     *time.Time
	Limit     int
}

// QuotaFilter scopes TelemetryStore.SummarizeQuota to a resolved UTC half-open
// interval [Since, Until).
type QuotaFilter struct {
	ProjectID string
	HarnessID string
	Since     time.Time
	Until     time.Time
}

// TelemetryStore persists usage/loop telemetry and computes quota aggregations.
type TelemetryStore interface {
	Record(ctx context.Context, event TelemetryEvent) (TelemetryEvent, error)
	List(ctx context.Context, filter TelemetryFilter) ([]TelemetryEvent, error)
	SummarizeQuota(ctx context.Context, filter QuotaFilter) ([]HarnessQuotaSummary, error)
	PruneBefore(ctx context.Context, projectID string, cutoff time.Time) (int64, error)
}

// PRFilter restricts WorktreeCacheStore.ListPullRequests.
type PRFilter struct {
	ProjectID  string
	ThreadID   string
	WorktreeID string
	State      PRState
	Limit      int
}

// WorktreeCacheStore persists worktree and PR/CI caches with FK-safe upsert
// and delete semantics.
type WorktreeCacheStore interface {
	// UpsertWorktree inserts or updates in place by (project_id, canonical_path),
	// preserving existing id and bumping version. Never uses INSERT OR REPLACE.
	UpsertWorktree(ctx context.Context, worktree WorktreeCache, expectedVersion int64) (WorktreeCache, error)
	GetWorktree(ctx context.Context, projectID, id string) (WorktreeCache, error)
	ListWorktrees(ctx context.Context, projectID, threadID string) ([]WorktreeCache, error)
	// DeleteWorktree refuses with ErrWorktreeHasChildren if child worktrees
	// reference id; otherwise detaches pull_request_cache.worktree_id = NULL
	// and deletes the worktree row in one transaction.
	DeleteWorktree(ctx context.Context, projectID, id string) (detachedPRs int64, err error)
	// UpsertPullRequest inserts or updates in place by (project_id, provider,
	// external_id), preserving existing id and bumping version.
	UpsertPullRequest(ctx context.Context, pr PullRequestCache, expectedVersion int64) (PullRequestCache, error)
	GetPullRequest(ctx context.Context, projectID, id string) (PullRequestCache, error)
	ListPullRequests(ctx context.Context, filter PRFilter) ([]PullRequestCache, error)
}

// AddLinkResult distinguishes a newly created cross-link from an idempotent
// match of an existing (project_id, from, to, relation) row.
type AddLinkResult struct {
	Link    CrossLink
	Created bool
}

// CrossLinkStore persists directed cross-links within a project.
type CrossLinkStore interface {
	AddLink(ctx context.Context, link CrossLink) (AddLinkResult, error)
	RemoveLink(ctx context.Context, projectID, id string) error
	// ListLinksForEntity returns both outgoing and incoming cross-links for
	// (projectID, kind, entityID) in one consistent read snapshot.
	ListLinksForEntity(ctx context.Context, projectID string, kind LinkEntityKind, entityID string) ([]CrossLink, error)
}

package turso

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
)

func i64(v int64) *int64 { return &v }

func TestTodoAndHandoverRoundTripAndOrdering(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "todo-handover.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	// Insert two todos with duplicate ordinal 1 to verify deterministic tie-break (ordinal, created_at, id).
	tB, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-b", ProjectID: "proj-a", ThreadID: "th-1", Ordinal: 1,
		Title: "Second created earlier", Status: projectstate.TodoPending,
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base, UpdatedAt: base,
	})
	if err != nil || tB.Version != 1 {
		t.Fatalf("create todo-b: %+v, %v", tB, err)
	}
	tA, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-a", ProjectID: "proj-a", ThreadID: "th-1", Ordinal: 1,
		Title: "Same ordinal created at same time, smaller ID", Status: projectstate.TodoInProgress,
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base, UpdatedAt: base,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Other project must be isolated.
	if _, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-other", ProjectID: "proj-b", ThreadID: "th-1", Ordinal: 0,
		Title: "Other project", Status: projectstate.TodoPending,
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatal(err)
	}

	list, err := store.Todos().ListByThread(ctx, "proj-a", "th-1", projectstate.TodoFilter{})
	if err != nil || len(list) != 2 || list[0].ID != "todo-a" || list[1].ID != "todo-b" {
		t.Fatalf("deterministic list order = %+v, err=%v", list, err)
	}

	// Reorder atomically: todo-b first, todo-a second (bumps versions to 2).
	if err := store.Todos().ReorderByThread(ctx, "proj-a", "th-1", []string{"todo-b", "todo-a"}, base.Add(time.Minute)); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	list, err = store.Todos().ListByThread(ctx, "proj-a", "th-1", projectstate.TodoFilter{})
	if err != nil || len(list) != 2 || list[0].ID != "todo-b" || list[0].Ordinal != 0 || list[0].Version != 2 || list[1].ID != "todo-a" || list[1].Ordinal != 1 {
		t.Fatalf("after reorder = %+v, err=%v", list, err)
	}

	// Stale expectedVersion 1 must fail with ErrVersionConflict.
	tA.Status = projectstate.TodoBlocked
	tA.BlockerReason = "waiting"
	tA.UpdatedAt = base.Add(2 * time.Minute)
	if _, err := store.Todos().Update(ctx, tA, 1); !errors.Is(err, projectstate.ErrVersionConflict) {
		t.Fatalf("stale update err = %v, want ErrVersionConflict", err)
	}
	updated, err := store.Todos().Update(ctx, tA, 2)
	if err != nil || updated.Version != 3 || updated.Status != projectstate.TodoBlocked {
		t.Fatalf("valid update = %+v, err=%v", updated, err)
	}

	// Handover sequence + verification reference.
	ver, err := store.Verifications().Record(ctx, projectstate.VerificationRun{
		ID: "ver-1", ProjectID: "proj-a", ThreadID: "th-1", Kind: projectstate.VerificationTest,
		Status: projectstate.VerificationPassed, Command: "go test ./...", ExitCode: i64(0),
		DurationMS: 200, Summary: "all green", RecordedByActor: projectstate.ActorSystem,
		RecordedByID: "runner", RedactionPolicyVersion: redaction.PolicyVersion,
		StartedAt: base, FinishedAt: base.Add(time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	h1, err := store.Handovers().Append(ctx, projectstate.Handover{
		ID: "h-1", ProjectID: "proj-a", ThreadID: "th-1", AuthorActor: projectstate.ActorBot,
		AuthorID: "coder", Summary: "step 1", CurrentState: "green", NextStep: "step 2",
		LastVerificationID: ver.ID, RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base,
	})
	if err != nil || h1.Sequence != 1 {
		t.Fatalf("append h1 = %+v, %v", h1, err)
	}
	h2, err := store.Handovers().Append(ctx, projectstate.Handover{
		ID: "h-2", ProjectID: "proj-a", ThreadID: "th-1", AuthorActor: projectstate.ActorHuman,
		AuthorID: "martin", Summary: "step 2", CurrentState: "ready", NextStep: "merge",
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base.Add(time.Minute),
	})
	if err != nil || h2.Sequence != 2 {
		t.Fatalf("append h2 = %+v, %v", h2, err)
	}
	// Cross-project verification reference must return ErrVerificationNotFound.
	if _, err := store.Handovers().Append(ctx, projectstate.Handover{
		ID: "h-bad", ProjectID: "proj-b", ThreadID: "th-1", AuthorActor: projectstate.ActorBot,
		AuthorID: "coder", Summary: "x", CurrentState: "y", NextStep: "z",
		LastVerificationID: ver.ID, RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base,
	}); !errors.Is(err, projectstate.ErrVerificationNotFound) {
		t.Fatalf("cross-project handover verification err = %v", err)
	}

	// Reopen database to verify durability.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	latest, err := store.Handovers().GetLatest(ctx, "proj-a", "th-1")
	if err != nil || latest.ID != "h-2" || latest.Sequence != 2 {
		t.Fatalf("latest handover after reopen = %+v, %v", latest, err)
	}
}

func TestNotesRoundTripCyrillicSearchAndNormalizationGuard(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	base := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)

	// Empty draft note stores Content as NULL on disk and round-trips as "".
	draft, err := store.Notes().Create(ctx, projectstate.Note{
		ID: "n-draft", ProjectID: "proj-a", Slug: "empty-draft", Title: "Чернова",
		Content: "", ContentHash: projectstate.ContentHash(""), Pinned: true,
		AuthorActor: projectstate.ActorHuman, AuthorID: "martin",
		UpdatedByActor: projectstate.ActorHuman, UpdatedByID: "martin",
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base, UpdatedAt: base,
	})
	if err != nil || draft.Version != 1 {
		t.Fatalf("create draft: %+v, %v", draft, err)
	}
	var isNull int
	if err := store.db.QueryRowContext(ctx, "SELECT content IS NULL FROM project_notes WHERE id = 'n-draft'").Scan(&isNull); err != nil || isNull != 1 {
		t.Fatalf("expected NULL content on disk, got %d, %v", isNull, err)
	}

	// Duplicate slug fails with ErrDuplicateSlug.
	if _, err := store.Notes().Create(ctx, projectstate.Note{
		ID: "n-dup", ProjectID: "proj-a", Slug: "empty-draft", Title: "Dup",
		ContentHash: projectstate.ContentHash(""), AuthorActor: projectstate.ActorHuman, AuthorID: "martin",
		UpdatedByActor: projectstate.ActorHuman, UpdatedByID: "martin",
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base, UpdatedAt: base,
	}); !errors.Is(err, projectstate.ErrDuplicateSlug) {
		t.Fatalf("duplicate slug err = %v", err)
	}

	// Create searchable Cyrillic note.
	if _, err := store.Notes().Create(ctx, projectstate.Note{
		ID: "n-arch", ProjectID: "proj-a", ThreadID: "th-1", Slug: "architecture",
		Title: "Архитектурни Бележки", Content: "Локалната БАЗА използва Turso.",
		ContentHash: projectstate.ContentHash("Локалната БАЗА използва Turso."),
		AuthorActor: projectstate.ActorBot, AuthorID: "architect",
		UpdatedByActor: projectstate.ActorBot, UpdatedByID: "architect",
		RedactionPolicyVersion: redaction.PolicyVersion, CreatedAt: base.Add(time.Minute), UpdatedAt: base.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	res, err := store.Notes().Search(ctx, projectstate.NoteSearchQuery{
		ProjectID: "proj-a", Text: "база turso", ScanLimit: 10,
	})
	if err != nil || res.QueryTerms != 2 || len(res.Hits) != 1 || res.Hits[0].Note.ID != "n-arch" || res.Hits[0].MatchedTerms != 2 || res.LimitReached {
		t.Fatalf("cyrillic search = %+v, err=%v", res, err)
	}

	// LimitReached with ScanLimit=1 (2 notes exist).
	limited, err := store.Notes().Search(ctx, projectstate.NoteSearchQuery{
		ProjectID: "proj-a", Text: "база", ScanLimit: 1,
	})
	if err != nil || !limited.LimitReached || len(limited.Hits) != 1 {
		t.Fatalf("limited search = %+v, err=%v", limited, err)
	}

	// Normalization version mismatch surfaces ErrSearchNormalizationMismatch.
	if _, err := store.db.ExecContext(ctx, "UPDATE project_notes SET search_normalization_version = 99 WHERE id = 'n-arch'"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Notes().Search(ctx, projectstate.NoteSearchQuery{
		ProjectID: "proj-a", Text: "база", ScanLimit: 10,
	}); !errors.Is(err, projectstate.ErrSearchNormalizationMismatch) {
		t.Fatalf("normalization mismatch err = %v", err)
	}
}

func TestTelemetryQuotaWindowAndRetentionPruning(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	dayStart := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	events := []projectstate.TelemetryEvent{
		{ID: "e-old", ProjectID: "proj-a", HarnessID: "claude", EventKind: projectstate.TelemetryTurn, InputTokens: 999, CostMicroUSD: 5000, RedactionPolicyVersion: "2", ObservedAt: dayStart.Add(-time.Second)},
		{ID: "e-1", ProjectID: "proj-a", HarnessID: "claude", EventKind: projectstate.TelemetryTurn, InputTokens: 100, OutputTokens: 50, CacheReadTokens: 20, CostMicroUSD: 1200, DurationMS: 300, HopCount: 1, RedactionPolicyVersion: "2", ObservedAt: dayStart},
		{ID: "e-2", ProjectID: "proj-a", HarnessID: "claude", EventKind: projectstate.TelemetryError, InputTokens: 10, ErrorCode: "timeout", ErrorSummary: "timed out", CostMicroUSD: 100, DurationMS: 500, HopCount: 2, RedactionPolicyVersion: "2", ObservedAt: dayStart.Add(2 * time.Hour)},
		{ID: "e-3", ProjectID: "proj-b", HarnessID: "codex", EventKind: projectstate.TelemetryBotHop, InputTokens: 40, OutputTokens: 60, CostMicroUSD: 400, DurationMS: 100, HopCount: 1, RedactionPolicyVersion: "2", ObservedAt: dayStart.Add(3 * time.Hour)},
		// Exactly at Until boundary is excluded by half-open [Since, Until).
		{ID: "e-next", ProjectID: "proj-a", HarnessID: "claude", EventKind: projectstate.TelemetryTurn, InputTokens: 777, CostMicroUSD: 9999, RedactionPolicyVersion: "2", ObservedAt: dayStart.Add(24 * time.Hour)},
	}
	for _, ev := range events {
		if _, err := store.Telemetry().Record(ctx, ev); err != nil {
			t.Fatalf("record %s: %v", ev.ID, err)
		}
	}

	window := projectstate.DecideQuotaWindow(projectstate.QuotaWindowFacts{Kind: projectstate.QuotaWindowDay, Now: dayStart.Add(5 * time.Hour)})
	summaries, err := store.Telemetry().SummarizeQuota(ctx, projectstate.QuotaFilter{Since: window.Since, Until: window.Until})
	if err != nil || len(summaries) != 2 {
		t.Fatalf("summaries = %+v, err=%v", summaries, err)
	}
	claude, codex := summaries[0], summaries[1]
	if claude.HarnessID != "claude" || claude.EventCount != 2 || claude.InputTokens != 110 || claude.OutputTokens != 50 || claude.CacheReadTokens != 20 || claude.CostMicroUSD != 1300 || claude.HopCount != 3 || claude.ErrorCount != 1 {
		t.Fatalf("claude quota = %+v", claude)
	}
	if codex.HarnessID != "codex" || codex.EventCount != 1 || codex.CostMicroUSD != 400 {
		t.Fatalf("codex quota = %+v", codex)
	}

	// Prune telemetry older than dayStart removes only e-old.
	pruned, err := store.Telemetry().PruneBefore(ctx, "proj-a", dayStart)
	if err != nil || pruned != 1 {
		t.Fatalf("pruned telemetry = %d, %v", pruned, err)
	}

	// Verification pruning skips runs referenced by thread_handovers.last_verification_id.
	oldTime := dayStart.Add(-48 * time.Hour)
	for _, id := range []string{"ver-keep", "ver-drop"} {
		if _, err := store.Verifications().Record(ctx, projectstate.VerificationRun{
			ID: id, ProjectID: "proj-a", Kind: projectstate.VerificationTest, Status: projectstate.VerificationPassed,
			Command: "go test", ExitCode: i64(0), DurationMS: 10, Summary: "ok",
			RecordedByActor: projectstate.ActorSystem, RecordedByID: "sys",
			RedactionPolicyVersion: "2", StartedAt: oldTime, FinishedAt: oldTime.Add(time.Second),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Handovers().Append(ctx, projectstate.Handover{
		ID: "h-ref", ProjectID: "proj-a", ThreadID: "th-1", AuthorActor: projectstate.ActorBot,
		AuthorID: "coder", Summary: "s", CurrentState: "c", NextStep: "n",
		LastVerificationID: "ver-keep", RedactionPolicyVersion: "2", CreatedAt: dayStart,
	}); err != nil {
		t.Fatal(err)
	}
	prunedVer, err := store.Verifications().PruneBefore(ctx, "proj-a", dayStart)
	if err != nil || prunedVer != 1 {
		t.Fatalf("pruned verifications = %d, %v (expected 1; ver-keep must survive)", prunedVer, err)
	}
	if _, err := store.Verifications().GetByID(ctx, "proj-a", "ver-keep"); err != nil {
		t.Fatalf("referenced verification was deleted: %v", err)
	}
	if _, err := store.Verifications().GetByID(ctx, "proj-a", "ver-drop"); !errors.Is(err, projectstate.ErrNotFound) {
		t.Fatalf("unreferenced verification survived: %v", err)
	}
}

func TestWorktreeAndPRCacheUpsertPreservesIDAndSafeDelete(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	wt, err := store.WorktreeCache().UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID: "wt-main", ProjectID: "proj-a", ThreadID: "th-1", Role: projectstate.WorktreeIntegration,
		CanonicalPath: "/tmp/wt/con-3", BranchName: "feature/con-3", BaseBranch: "main",
		Availability: projectstate.WorktreeAvailable, SyncedAt: now,
	}, 0)
	if err != nil || wt.ID != "wt-main" || wt.Version != 1 {
		t.Fatalf("insert wt = %+v, %v", wt, err)
	}

	child, err := store.WorktreeCache().UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID: "wt-child", ProjectID: "proj-a", ThreadID: "th-1", ParentWorktreeID: wt.ID,
		Role: projectstate.WorktreeChild, CanonicalPath: "/tmp/wt/con-3-child",
		BranchName: "feature/con-3-child", Availability: projectstate.WorktreeAvailable, SyncedAt: now,
	}, 0)
	if err != nil || child.ParentWorktreeID != wt.ID {
		t.Fatalf("insert child wt = %+v, %v", child, err)
	}

	pr, err := store.WorktreeCache().UpsertPullRequest(ctx, projectstate.PullRequestCache{
		ID: "pr-1", ProjectID: "proj-a", ThreadID: "th-1", WorktreeID: wt.ID,
		Provider: projectstate.PRProviderGitHub, ExternalID: "42",
		URL: "https://github.com/MartinAndreev/conduit/pull/42", Title: "CON-3 store",
		HeadBranch: "feature/con-3", BaseBranch: "main", State: projectstate.PRStateOpen,
		CIStatus: projectstate.CIPending, RedactionPolicyVersion: "2", SyncedAt: now,
	}, 0)
	if err != nil || pr.Version != 1 {
		t.Fatalf("insert pr = %+v, %v", pr, err)
	}

	// Re-upserting wt at the same canonical_path with a DIFFERENT candidate ID
	// updates in place, preserves wt-main, bumps version to 2, and does NOT break
	// the FK from pull_request_cache or child worktree!
	reupserted, err := store.WorktreeCache().UpsertWorktree(ctx, projectstate.WorktreeCache{
		ID: "wt-new-candidate-id", ProjectID: "proj-a", ThreadID: "th-1", Role: projectstate.WorktreeIntegration,
		CanonicalPath: "/tmp/wt/con-3", BranchName: "feature/con-3", HeadCommitSHA: "deadbeef",
		Dirty: true, Availability: projectstate.WorktreeAvailable, SyncedAt: now.Add(time.Minute),
	}, 0)
	if err != nil || reupserted.ID != "wt-main" || reupserted.Version != 2 || !reupserted.Dirty {
		t.Fatalf("upsert in place = %+v, %v", reupserted, err)
	}

	// Deleting parent while child exists must fail with ErrWorktreeHasChildren.
	if _, err := store.WorktreeCache().DeleteWorktree(ctx, "proj-a", wt.ID); !errors.Is(err, projectstate.ErrWorktreeHasChildren) {
		t.Fatalf("delete parent with child err = %v", err)
	}

	// Delete child first, then parent; parent deletion detaches PR worktree_id to "".
	if _, err := store.WorktreeCache().DeleteWorktree(ctx, "proj-a", child.ID); err != nil {
		t.Fatalf("delete child: %v", err)
	}
	detached, err := store.WorktreeCache().DeleteWorktree(ctx, "proj-a", wt.ID)
	if err != nil || detached != 1 {
		t.Fatalf("delete parent detached=%d, err=%v", detached, err)
	}
	gotPR, err := store.WorktreeCache().GetPullRequest(ctx, "proj-a", pr.ID)
	if err != nil || gotPR.WorktreeID != "" || gotPR.Version != 2 {
		t.Fatalf("pr after worktree delete = %+v, %v", gotPR, err)
	}
}

func TestCrossLinksIdempotencyBidirectionalAndIsolation(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	now := time.Date(2026, 12, 10, 13, 0, 0, 0, time.UTC)

	first, err := store.CrossLinks().AddLink(ctx, projectstate.CrossLink{
		ID: "l-1", ProjectID: "proj-a", FromKind: projectstate.LinkNote, FromID: "note-1",
		ToKind: projectstate.LinkFile, ToID: "internal/storage/turso/schema/schema.go",
		Relation: projectstate.LinkDocuments, CreatedByActor: projectstate.ActorHuman,
		CreatedByID: "martin", CreatedAt: now,
	})
	if err != nil || !first.Created || first.Link.ID != "l-1" {
		t.Fatalf("first add = %+v, %v", first, err)
	}
	dup, err := store.CrossLinks().AddLink(ctx, projectstate.CrossLink{
		ID: "l-2", ProjectID: "proj-a", FromKind: projectstate.LinkNote, FromID: "note-1",
		ToKind: projectstate.LinkFile, ToID: "internal/storage/turso/schema/schema.go",
		Relation: projectstate.LinkDocuments, CreatedByActor: projectstate.ActorBot,
		CreatedByID: "coder", CreatedAt: now.Add(time.Minute),
	})
	if err != nil || dup.Created || dup.Link.ID != "l-1" {
		t.Fatalf("idempotent add = %+v, %v", dup, err)
	}
	// Artifact incoming link to note-1.
	if _, err := store.CrossLinks().AddLink(ctx, projectstate.CrossLink{
		ID: "l-3", ProjectID: "proj-a", FromKind: projectstate.LinkArtifact, FromID: "plan-con-3",
		ToKind: projectstate.LinkNote, ToID: "note-1",
		Relation: projectstate.LinkReferences, CreatedByActor: projectstate.ActorBot,
		CreatedByID: "architect", CreatedAt: now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	// Other project link must not leak.
	if _, err := store.CrossLinks().AddLink(ctx, projectstate.CrossLink{
		ID: "l-other", ProjectID: "proj-b", FromKind: projectstate.LinkNote, FromID: "note-1",
		ToKind: projectstate.LinkThread, ToID: "th-x",
		Relation: projectstate.LinkDocuments, CreatedByActor: projectstate.ActorHuman,
		CreatedByID: "martin", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	links, err := store.CrossLinks().ListLinksForEntity(ctx, "proj-a", projectstate.LinkNote, "note-1")
	if err != nil || len(links) != 2 || links[0].ID != "l-1" || links[1].ID != "l-3" {
		t.Fatalf("bidirectional links = %+v, %v", links, err)
	}
	if err := store.CrossLinks().RemoveLink(ctx, "proj-a", "l-1"); err != nil {
		t.Fatal(err)
	}
	links, err = store.CrossLinks().ListLinksForEntity(ctx, "proj-a", projectstate.LinkNote, "note-1")
	if err != nil || len(links) != 1 || links[0].ID != "l-3" {
		t.Fatalf("links after remove = %+v, %v", links, err)
	}
}

// Simulates a mid-transaction failure in ReorderByThread (missing second ID) to
// prove rollback restores prior ordinals and leaves the pooled connection usable.
func TestReorderRollbackCrashRecovery(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	now := time.Date(2026, 12, 10, 13, 30, 0, 0, time.UTC)

	if _, err := store.Todos().Create(ctx, projectstate.Todo{
		ID: "todo-1", ProjectID: "proj-a", ThreadID: "th-1", Ordinal: 5,
		Title: "Keep ordinal 5", Status: projectstate.TodoPending,
		RedactionPolicyVersion: "2", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Todos().ReorderByThread(ctx, "proj-a", "th-1", []string{"todo-1", "missing-todo"}, now.Add(time.Minute)); !errors.Is(err, projectstate.ErrNotFound) {
		t.Fatalf("partial reorder err = %v, want ErrNotFound", err)
	}
	got, err := store.Todos().Get(ctx, "proj-a", "todo-1")
	if err != nil || got.Ordinal != 5 || got.Version != 1 {
		t.Fatalf("todo-1 after rollback = %+v, %v", got, err)
	}
}

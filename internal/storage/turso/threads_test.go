package turso

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/threads"
)

func TestThreadsStoreCRUDAndTaskUniqueness(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "threads.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ts := store.Threads()

	free, err := ts.CreateThread(ctx, threads.Thread{
		ID:        "thr_1",
		ProjectID: "proj_1",
		Kind:      threads.ThreadKindFree,
		Status:    threads.ThreadStatusActive,
		Title:     "Explore caching",
		Slug:      "explore-caching",
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Duplicate slug refused.
	if _, err := ts.CreateThread(ctx, threads.Thread{
		ID:        "thr_dup",
		ProjectID: "proj_1",
		Kind:      threads.ThreadKindFree,
		Status:    threads.ThreadStatusActive,
		Title:     "Explore caching 2",
		Slug:      "explore-caching",
		Version:   1,
		CreatedAt: now,
		UpdatedAt: now,
	}); !errors.Is(err, threads.ErrDuplicateSlug) {
		t.Fatalf("duplicate slug err = %v, want ErrDuplicateSlug", err)
	}

	// Promote free -> task with 1:1 linked task.
	promotedAt := now.Add(time.Minute)
	free.Kind = threads.ThreadKindTask
	free.IntegrationWorktreeID = "wt_int_1"
	free.BaseBranch = "main"
	free.LinkedTaskKind = threads.LinkedTaskExternalStory
	free.LinkedTaskID = "CON-8"
	free.PromotedAt = &promotedAt
	free.UpdatedAt = promotedAt

	updated, err := ts.UpdateThread(ctx, free, 1)
	if err != nil || updated.Version != 2 || updated.Kind != threads.ThreadKindTask {
		t.Fatalf("UpdateThread = (%+v, %v)", updated, err)
	}

	// Second thread linking same task must fail with ErrTaskAlreadyLinked.
	if _, err := ts.CreateThread(ctx, threads.Thread{
		ID:             "thr_2",
		ProjectID:      "proj_1",
		Kind:           threads.ThreadKindTask,
		Status:         threads.ThreadStatusActive,
		Title:          "Duplicate task link",
		Slug:           "duplicate-task-link",
		LinkedTaskKind: threads.LinkedTaskExternalStory,
		LinkedTaskID:   "CON-8",
		Version:        1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}); !errors.Is(err, threads.ErrTaskAlreadyLinked) {
		t.Fatalf("duplicate linked task err = %v, want ErrTaskAlreadyLinked", err)
	}

	foundThread, found, err := ts.FindThreadByTask(ctx, "proj_1", threads.LinkedTaskExternalStory, "CON-8")
	if err != nil || !found || foundThread.ID != "thr_1" {
		t.Fatalf("FindThreadByTask = (%+v, %v, %v)", foundThread, found, err)
	}

	// Worktree metadata upsert/get/list/delete.
	meta, err := ts.UpsertWorktreeMetadata(ctx, threads.WorktreeMetadata{
		WorktreeID:      "wt_child_1",
		ProjectID:       "proj_1",
		OwnerBotID:      "coder",
		ConflictFiles:   []string{"README.md", "main.go"},
		ConflictMessage: "conflict in README.md",
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatal(err)
	}
	gotMeta, ok, err := ts.GetWorktreeMetadata(ctx, "proj_1", meta.WorktreeID)
	if err != nil || !ok || len(gotMeta.ConflictFiles) != 2 || gotMeta.OwnerBotID != "coder" {
		t.Fatalf("GetWorktreeMetadata = (%+v, %v, %v)", gotMeta, ok, err)
	}
	if err := ts.DeleteWorktreeMetadata(ctx, "proj_1", meta.WorktreeID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ts.GetWorktreeMetadata(ctx, "proj_1", meta.WorktreeID); err != nil || ok {
		t.Fatalf("expected deleted metadata, got ok=%v err=%v", ok, err)
	}
}

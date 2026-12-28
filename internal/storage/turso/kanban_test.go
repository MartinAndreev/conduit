package turso_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/kanban"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestTursoKanbanCRUDAndOptimisticConcurrency(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	ks := store.Kanban()
	now := time.Now().UTC().Truncate(time.Millisecond)

	created, err := ks.Create(ctx, kanban.Card{
		ID:          "card-1",
		ProjectID:   "proj-1",
		Key:         "LOCAL-1",
		Title:       "Implement global Kanban",
		Description: "Unified and grouped swimlanes",
		Status:      kanban.StatusBacklog,
		Priority:    2,
		Position:    100,
		Labels:      []string{"ui", "con-16"},
		Assignee:    "martin",
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("expected version 1, got %d", created.Version)
	}

	got, err := ks.Get(ctx, "proj-1", "card-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "Implement global Kanban" || len(got.Labels) != 2 {
		t.Fatalf("unexpected fetched card: %+v", got)
	}

	got.Status = kanban.StatusInProgress
	got.Position = 50
	got.UpdatedAt = now.Add(time.Minute)
	updated, err := ks.Update(ctx, got, 1)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Version != 2 || updated.Status != kanban.StatusInProgress {
		t.Fatalf("unexpected updated card: %+v", updated)
	}

	// Stale expectedVersion returns ErrVersionConflict.
	if _, err := ks.Update(ctx, updated, 1); !errors.Is(err, kanban.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	list, err := ks.List(ctx, kanban.CardFilter{ProjectID: "proj-1"})
	if err != nil || len(list) != 1 {
		t.Fatalf("List: len=%d err=%v", len(list), err)
	}

	if err := ks.Delete(ctx, "proj-1", "card-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := ks.Get(ctx, "proj-1", "card-1"); !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

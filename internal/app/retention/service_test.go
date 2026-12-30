package retention_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	appretention "github.com/MartinAndreev/conduit/internal/app/retention"
	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestRetentionServicePersistAndPurge(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(tmp, "conduit.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)
	if _, err := store.Events().Append(ctx, events.Event{
		ID: "ev-old", RunID: "run-1", Kind: "provider.tool_completed",
		PayloadVersion: 1, Payload: []byte(`{"ok":true}`), Provenance: "provider",
		ObservedAt: now.AddDate(0, 0, -20),
	}); err != nil {
		t.Fatalf("append event: %v", err)
	}

	statePath := filepath.Join(tmp, "retention-config.json")
	var liveEvents []string
	svc := appretention.NewService(appretention.Config{
		Store:     store,
		StatePath: statePath,
		Now:       func() time.Time { return now },
		PublishLive: func(kind string, _ any) {
			liveEvents = append(liveEvents, kind)
		},
	})

	snap, err := svc.GetSnapshot(ctx)
	if err != nil {
		t.Fatalf("GetSnapshot: %v", err)
	}
	if !snap.Policy.Enabled || snap.Policy.EventJournalDays != 14 || snap.Policy.TelemetryDays != 60 {
		t.Fatalf("unexpected default policy: %+v", snap.Policy)
	}

	// Update policy and verify persistence across restart.
	updatedPolicy := snap.Policy
	updatedPolicy.EventJournalDays = 7
	updatedPolicy.SessionsDays = 45
	if _, err := svc.UpdatePolicy(ctx, updatedPolicy); err != nil {
		t.Fatalf("UpdatePolicy: %v", err)
	}
	svc2 := appretention.NewService(appretention.Config{
		Store:     store,
		StatePath: statePath,
		Now:       func() time.Time { return now },
	})
	if p := svc2.Policy(); p.EventJournalDays != 7 || p.SessionsDays != 45 {
		t.Fatalf("persisted policy mismatch: %+v", p)
	}

	// Run manual purge and verify event deleted + snapshot records last_run.
	resp, err := svc.RunPurgeNow(ctx)
	if err != nil {
		t.Fatalf("RunPurgeNow: %v", err)
	}
	if resp.Result.EventJournalDeleted != 1 {
		t.Fatalf("EventJournalDeleted = %d, want 1", resp.Result.EventJournalDeleted)
	}
	snapAfter, err := svc.GetSnapshot(ctx)
	if err != nil || snapAfter.LastRun == nil || snapAfter.LastRun.EventJournalDeleted != 1 {
		t.Fatalf("expected LastRun populated in snapshot, got %+v err=%v", snapAfter, err)
	}
	if len(liveEvents) < 2 {
		t.Fatalf("expected live update & purge events, got %v", liveEvents)
	}
}

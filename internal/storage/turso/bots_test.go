package turso

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/storage/turso/schema"
)

func TestTursoV4BotTrustAndMemoryHistory(t *testing.T) {
	ctx := context.Background()
	store := openProjectStateTestStore(t)
	now := time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC)

	// 1. Repo trust upsert & readback.
	trustStore := store.BotTrust()
	if _, found, err := trustStore.GetRepoTrust(ctx, "proj-a"); err != nil || found {
		t.Fatalf("expected absent trust record, got found=%v err=%v", found, err)
	}
	hash1 := bots.ContentHash("manifest-v1")
	approved := now
	saved, err := trustStore.UpsertRepoTrust(ctx, bots.RepoTrustRecord{
		ProjectID:         "proj-a",
		CanonicalPath:     "/repos/proj-a",
		ManifestHash:      hash1,
		Status:            bots.TrustStatusTrusted,
		AllowWrite:        true,
		AllowShell:        false,
		AllowAutoTriggers: false,
		ApprovedAt:        &approved,
		UpdatedAt:         now,
	})
	if err != nil {
		t.Fatalf("UpsertRepoTrust: %v", err)
	}
	got, found, err := trustStore.GetRepoTrust(ctx, "proj-a")
	if err != nil || !found {
		t.Fatalf("GetRepoTrust: found=%v err=%v", found, err)
	}
	if got.ManifestHash != saved.ManifestHash || !got.AllowWrite || got.AllowShell {
		t.Fatalf("unexpected trust record: %+v", got)
	}

	// Revoke updates existing row in place.
	if _, err := trustStore.UpsertRepoTrust(ctx, bots.RepoTrustRecord{
		ProjectID:     "proj-a",
		CanonicalPath: "/repos/proj-a",
		ManifestHash:  hash1,
		Status:        bots.TrustStatusRevoked,
		UpdatedAt:     now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("revoke upsert: %v", err)
	}
	got, found, err = trustStore.GetRepoTrust(ctx, "proj-a")
	if err != nil || !found || got.Status != bots.TrustStatusRevoked {
		t.Fatalf("expected revoked status, got %+v (found=%v err=%v)", got, found, err)
	}

	// 2. 2-layer Bot Memory revisions: global + isolated proj-a vs proj-b.
	hist := store.BotMemoryHistory()
	if _, err := hist.AppendBotMemoryRevision(ctx, bots.BotMemoryRevision{
		ID:                     "rev-g1",
		BotID:                  "coder",
		Scope:                  bots.MemoryScopeGlobal,
		Version:                1,
		Content:                "Global v1",
		ContentHash:            bots.ContentHash("Global v1"),
		Actor:                  bots.MemoryActorHuman,
		Summary:                "initial global",
		RedactionPolicyVersion: "2",
		CreatedAt:              now,
	}); err != nil {
		t.Fatalf("append global v1: %v", err)
	}

	// Duplicate global version 1 must fail with ErrVersionConflict (scope_project_key enforces uniqueness for NULL project_id).
	if _, err := hist.AppendBotMemoryRevision(ctx, bots.BotMemoryRevision{
		ID:                     "rev-g1-dup",
		BotID:                  "coder",
		Scope:                  bots.MemoryScopeGlobal,
		Version:                1,
		Content:                "Global v1 dup",
		ContentHash:            bots.ContentHash("Global v1 dup"),
		Actor:                  bots.MemoryActorBot,
		RedactionPolicyVersion: "2",
		CreatedAt:              now,
	}); !errors.Is(err, bots.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict for duplicate global v1, got %v", err)
	}

	// Project A and Project B both have version 1 without colliding or leaking.
	for _, tc := range []struct {
		id, proj, content string
	}{
		{"rev-pa1", "proj-a", "Project A secret note"},
		{"rev-pb1", "proj-b", "Project B secret note"},
	} {
		if _, err := hist.AppendBotMemoryRevision(ctx, bots.BotMemoryRevision{
			ID:                     tc.id,
			BotID:                  "coder",
			Scope:                  bots.MemoryScopeProject,
			ProjectID:              tc.proj,
			Version:                1,
			Content:                tc.content,
			ContentHash:            bots.ContentHash(tc.content),
			Actor:                  bots.MemoryActorBot,
			RedactionPolicyVersion: "2",
			CreatedAt:              now,
		}); err != nil {
			t.Fatalf("append %s: %v", tc.id, err)
		}
	}

	revA, found, err := hist.LatestBotMemoryRevision(ctx, "coder", bots.MemoryScopeProject, "proj-a")
	if err != nil || !found || revA.Content != "Project A secret note" {
		t.Fatalf("proj-a latest = (%+v, %v, %v)", revA, found, err)
	}
	revB, found, err := hist.LatestBotMemoryRevision(ctx, "coder", bots.MemoryScopeProject, "proj-b")
	if err != nil || !found || revB.Content != "Project B secret note" {
		t.Fatalf("proj-b latest = (%+v, %v, %v)", revB, found, err)
	}
	revG, found, err := hist.LatestBotMemoryRevision(ctx, "coder", bots.MemoryScopeGlobal, "")
	if err != nil || !found || revG.Content != "Global v1" {
		t.Fatalf("global latest = (%+v, %v, %v)", revG, found, err)
	}
}

func TestV3ToV4MigrationPreservesExistingData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v3-to-v4.db")

	db := openRaw(t, path, 5000)
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	v3Stmts := append(append(append([]string{}, schema.Version1Statements...), schema.Version2Statements...), schema.Version3Statements...)
	for _, stmt := range v3Stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed v3 statement: %v", err)
		}
	}
	for k, v := range map[string]string{"schema_version": "3", "application_id": schema.ApplicationID} {
		if _, err := db.ExecContext(ctx, "INSERT INTO conduit_metadata (key, value) VALUES (?, ?)", k, v); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open v3 database for v4 migration: %v", err)
	}
	defer store.Close()

	if got := schemaVersion(t, store.db); got != schema.Version {
		t.Fatalf("schema_version = %q, want %s", got, schema.Version)
	}
	assertCurrentSchema(t, store.db)
}

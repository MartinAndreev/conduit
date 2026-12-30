package turso_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/approvals"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/memory"
	"github.com/MartinAndreev/conduit/internal/memory/records"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func TestInspectStorageStatsAndRetentionPurge(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "conduit.db")
	store, err := turso.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	oldTime := now.AddDate(0, 0, -45)
	recentTime := now.AddDate(0, 0, -2)

	// 1. Seed old and recent event_journal entries.
	bigPayload := []byte(`{"body":"` + strings.Repeat("x", 4096) + `"}`)
	if _, err := store.Events().Append(ctx, events.Event{
		ID: "ev-old", RunID: "run-old", Kind: "provider.tool_completed",
		PayloadVersion: 1, Payload: bigPayload, Provenance: "provider", ObservedAt: oldTime,
	}); err != nil {
		t.Fatalf("append old event: %v", err)
	}
	if _, err := store.Events().Append(ctx, events.Event{
		ID: "ev-new", RunID: "run-new", Kind: "provider.tool_completed",
		PayloadVersion: 1, Payload: []byte(`{"body":"recent"}`), Provenance: "provider", ObservedAt: recentTime,
	}); err != nil {
		t.Fatalf("append recent event: %v", err)
	}

	// 2. Seed closed old session + open old session (open must NOT be purged!).
	if _, err := store.Sessions().Save(ctx, sessions.Record{
		ID: "sess-old-closed", ProjectID: "proj-1", RunID: "run-old", AttemptID: "att-1",
		AssignmentID: "asgn-1", Revision: 1, AdapterSessionID: "ad-1", State: "closed",
		CreatedAt: oldTime, UpdatedAt: oldTime,
	}, 0); err != nil {
		t.Fatalf("create old closed session: %v", err)
	}
	if _, err := store.Sessions().Save(ctx, sessions.Record{
		ID: "sess-old-active", ProjectID: "proj-1", RunID: "run-act", AttemptID: "att-2",
		AssignmentID: "asgn-2", Revision: 1, AdapterSessionID: "ad-2", State: "active",
		CreatedAt: oldTime, UpdatedAt: oldTime,
	}, 0); err != nil {
		t.Fatalf("create old active session: %v", err)
	}

	// 3. Seed old chat message with bulky collapsible_json AND verify content survives purge.
	if _, err := store.Chat().CreateConversation(ctx, domainchat.Conversation{
		ID: "conv-1", ProjectID: "proj-1", ThreadID: "thr-1", Mode: domainchat.ModeGroup,
		CreatedAt: oldTime, UpdatedAt: oldTime,
	}); err != nil {
		t.Fatalf("create conv: %v", err)
	}
	if _, err := store.Chat().AppendMessage(ctx, domainchat.Message{
		ID: "msg-old", ConversationID: "conv-1", AuthorKind: domainchat.AuthorBot, AuthorID: "coder",
		Content: "Durable chat reply must survive!",
		Collapsible: []domainchat.CollapsibleEntry{
			{Kind: "tool_activity", Label: "Read file", Detail: strings.Repeat("t", 2048), Collapsed: true},
		},
		RedactionPolicyVersion: "v2", CreatedAt: oldTime,
	}, nil); err != nil {
		t.Fatalf("append old msg: %v", err)
	}

	// 4. Seed read old notification + unread old notification (unread must survive).
	if _, err := store.Approvals().CreateNotification(ctx, approvals.Notification{
		ID: "notif-old-read", ProjectID: "proj-1", Kind: approvals.NotificationApprovalResolved,
		Severity: approvals.SeverityInfo, Title: "Old read", Body: "done",
		ReadAt: &oldTime, CreatedAt: oldTime,
	}); err != nil {
		t.Fatalf("create old read notif: %v", err)
	}
	if _, err := store.Approvals().CreateNotification(ctx, approvals.Notification{
		ID: "notif-old-unread", ProjectID: "proj-1", Kind: approvals.NotificationApprovalPending,
		Severity: approvals.SeverityWarning, Title: "Unread", Body: "still unread",
		CreatedAt: oldTime,
	}); err != nil {
		t.Fatalf("create old unread notif: %v", err)
	}

	// 5. Seed old durable Project Memory record (MUST NEVER be purged!).
	recSvc := records.Service{Store: store.MemoryRecords()}
	if _, err := recSvc.CreateRecord(ctx, records.CreateRequest{
		Producer: memory.ProducerHuman, Actor: memory.ActorHuman, Author: "martin",
		Category: memory.CategoryDecision, Content: "Durable memory must never be deleted",
		Scope: memory.Scope{ProjectID: "proj-1", Visibility: memory.VisibilityProject, Origin: memory.OriginHuman},
		Now:   oldTime,
	}); err != nil {
		t.Fatalf("create memory record: %v", err)
	}

	// 6. Seed old telemetry event (older than 60d -> 75d old).
	if _, err := store.Telemetry().Record(ctx, projectstate.TelemetryEvent{
		ID: "tel-old", ProjectID: "proj-1", HarnessID: "claude", EventKind: projectstate.TelemetryTurn,
		InputTokens: 100, OutputTokens: 50, RedactionPolicyVersion: "v2",
		ObservedAt: now.AddDate(0, 0, -75),
	}); err != nil {
		t.Fatalf("record old telemetry: %v", err)
	}

	// Inspect stats before purge.
	before, err := store.InspectStorageStats(ctx)
	if err != nil {
		t.Fatalf("InspectStorageStats before: %v", err)
	}
	if before.TotalBytes <= 0 || len(before.Tables) == 0 {
		t.Fatalf("expected non-empty stats, got %+v", before)
	}
	if before.ActivityTracesRows != 1 || before.ActivityTracesBytes < 2048 {
		t.Fatalf("expected 1 activity trace >= 2048 bytes, got rows=%d bytes=%d", before.ActivityTracesRows, before.ActivityTracesBytes)
	}

	// Run purge with default policy.
	res, err := store.RunRetentionPurge(ctx, turso.DefaultRetentionPolicy(), now)
	if err != nil {
		t.Fatalf("RunRetentionPurge: %v", err)
	}
	if res.EventJournalDeleted != 1 {
		t.Fatalf("EventJournalDeleted = %d, want 1", res.EventJournalDeleted)
	}
	if res.SessionsDeleted != 1 {
		t.Fatalf("SessionsDeleted = %d, want 1 (closed only)", res.SessionsDeleted)
	}
	if res.NotificationsDeleted != 1 {
		t.Fatalf("NotificationsDeleted = %d, want 1 (read only)", res.NotificationsDeleted)
	}
	if res.ActivityTracesCleared != 1 {
		t.Fatalf("ActivityTracesCleared = %d, want 1", res.ActivityTracesCleared)
	}
	if res.TelemetryDeleted != 1 {
		t.Fatalf("TelemetryDeleted = %d, want 1", res.TelemetryDeleted)
	}

	// Verify durable data survived intact!
	msgs, err := store.Chat().ListMessages(ctx, "conv-1", 0, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "Durable chat reply must survive!" || len(msgs[0].Collapsible) != 0 {
		t.Fatalf("unexpected chat messages after purge: %+v err=%v", msgs, err)
	}
	if _, err := store.Sessions().Get(ctx, "sess-old-active"); err != nil {
		t.Fatalf("active session should survive purge: %v", err)
	}
	after, err := store.InspectStorageStats(ctx)
	if err != nil {
		t.Fatalf("InspectStorageStats after: %v", err)
	}
	if after.ActivityTracesRows != 0 || after.ActivityTracesBytes != 0 {
		t.Fatalf("expected activity traces cleared, got rows=%d bytes=%d", after.ActivityTracesRows, after.ActivityTracesBytes)
	}
	for _, tbl := range after.Tables {
		if tbl.Name == "memory_records" && tbl.RowCount != 1 {
			t.Fatalf("memory_records must never be purged, got row_count=%d", tbl.RowCount)
		}
	}
}

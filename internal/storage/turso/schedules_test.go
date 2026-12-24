package turso

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/schedules"
)

func TestTursoSchedulesCRUDRunHistoryAndHeartbeat(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "schedules.db")
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	schedStore := store.Schedules()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	next := now.Add(time.Hour)

	created, err := schedStore.CreateSchedule(ctx, schedules.ScheduledTask{
		ID:               "sched-1",
		Scope:            schedules.ScopeProject,
		ProjectID:        "proj-1",
		Name:             "Nightly race audit",
		Prompt:           "Run go test -race ./...",
		TargetBotID:      "tester",
		HarnessID:        "codex",
		ExecutionMode:    schedules.ModeActionWorktree,
		Spec:             schedules.ScheduleSpec{Kind: schedules.KindDaily, Timezone: "UTC", Hour: 2, Minute: 0},
		WakePolicy:       schedules.WakePolicyRunOnWake,
		WakeGraceSeconds: 3600,
		Enabled:          true,
		NextRunAt:        &next,
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("expected version 1, got %d", created.Version)
	}

	got, err := schedStore.GetSchedule(ctx, "sched-1")
	if err != nil || got.Name != "Nightly race audit" || got.ExecutionMode != schedules.ModeActionWorktree {
		t.Fatalf("GetSchedule: err=%v got=%+v", err, got)
	}

	got.Enabled = false
	got.UpdatedAt = now.Add(time.Minute)
	updated, err := schedStore.UpdateSchedule(ctx, got, 1)
	if err != nil || updated.Enabled || updated.Version != 2 {
		t.Fatalf("UpdateSchedule: err=%v updated=%+v", err, updated)
	}

	// Persist run + token cost accounting.
	fin := now.Add(2 * time.Minute)
	run, err := schedStore.CreateRun(ctx, schedules.ScheduleRun{
		ID:            "run-1",
		ScheduleID:    "sched-1",
		ScheduleName:  "Nightly race audit",
		Scope:         schedules.ScopeProject,
		ProjectID:     "proj-1",
		TargetBotID:   "tester",
		TriggerKind:   schedules.TriggerScheduled,
		ExecutionMode: schedules.ModeActionWorktree,
		Status:        schedules.RunRunning,
		WorktreeID:    "wt-auto-1",
		StartedAt:     now,
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	run.Status = schedules.RunCompleted
	run.Summary = "All packages passed"
	run.DraftPRURL = "https://github.com/acme/repo/pull/99"
	run.InputTokens = 1200
	run.OutputTokens = 450
	run.CostMicroUSD = 3200
	run.FinishedAt = &fin
	if _, err := schedStore.FinishRun(ctx, run); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}

	runs, err := schedStore.ListRuns(ctx, schedules.RunFilter{ScheduleID: "sched-1"})
	if err != nil || len(runs) != 1 || runs[0].InputTokens != 1200 || runs[0].DraftPRURL == "" {
		t.Fatalf("ListRuns: err=%v runs=%+v", err, runs)
	}

	// Heartbeat persistence.
	if err := schedStore.WriteLastHeartbeat(ctx, now); err != nil {
		t.Fatalf("WriteLastHeartbeat: %v", err)
	}
	hb, ok, err := schedStore.ReadLastHeartbeat(ctx)
	if err != nil || !ok || !hb.Equal(now) {
		t.Fatalf("ReadLastHeartbeat: err=%v ok=%v hb=%s", err, ok, hb)
	}

	if err := schedStore.DeleteSchedule(ctx, "sched-1"); err != nil {
		t.Fatalf("DeleteSchedule: %v", err)
	}
}

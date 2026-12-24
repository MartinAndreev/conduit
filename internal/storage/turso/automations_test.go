package turso

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/automations"
	"github.com/MartinAndreev/conduit/internal/storage/turso/schema"
)

func TestTursoAutomationsCRUDAndLoopStats(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "automations.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	autoStore := store.Automations()
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)

	paused, err := autoStore.GetGlobalPaused(ctx)
	if err != nil || paused {
		t.Fatalf("initial global paused = (%v, %v), want (false, nil)", paused, err)
	}
	if err := autoStore.SetGlobalPaused(ctx, true); err != nil {
		t.Fatalf("set global paused: %v", err)
	}
	paused, err = autoStore.GetGlobalPaused(ctx)
	if err != nil || !paused {
		t.Fatalf("global paused after set = (%v, %v), want (true, nil)", paused, err)
	}

	rule, err := autoStore.UpsertRule(ctx, automations.Rule{
		ID:                 "rule_coder_review",
		Name:               "Coder to Reviewer",
		ProjectID:          "proj-1",
		TriggerKind:        automations.TriggerTaskCompleted,
		Filter:             automations.TriggerFilter{SourceBotID: "coder"},
		TargetBotID:        "reviewer",
		ActionKind:         automations.ActionRunBotTurn,
		PromptTemplate:     "Review changes on {{branch}}",
		ExecutionMode:      automations.ModeReadOnly,
		Enabled:            true,
		Trusted:            true,
		Source:             automations.SourceUser,
		CooldownSeconds:    60,
		MaxTriggersPerHour: 10,
		MaxChainDepth:      3,
		CreatedAt:          now,
		UpdatedAt:          now,
	})
	if err != nil {
		t.Fatalf("upsert rule: %v", err)
	}
	if rule.ID != "rule_coder_review" {
		t.Fatalf("rule ID = %q", rule.ID)
	}

	// Global rule (no project_id) should also show up when listing for proj-1.
	if _, err := autoStore.UpsertRule(ctx, automations.Rule{
		ID:          "rule_global_ci",
		Name:        "Global CI Triage",
		TriggerKind: automations.TriggerCIFailed,
		TargetBotID: "coder",
		ActionKind:  automations.ActionRunBotTurn,
		Enabled:     true,
		Trusted:     true,
		Source:      automations.SourceUser,
		CreatedAt:   now.Add(time.Second),
		UpdatedAt:   now.Add(time.Second),
	}); err != nil {
		t.Fatalf("upsert global rule: %v", err)
	}

	got, ok, err := autoStore.GetRule(ctx, "rule_coder_review")
	if err != nil || !ok || got.Filter.SourceBotID != "coder" {
		t.Fatalf("get rule = (%+v, %v, %v)", got, ok, err)
	}

	list, err := autoStore.ListRules(ctx, "proj-1")
	if err != nil || len(list) != 2 {
		t.Fatalf("list rules for proj-1 = (%d, %v), want 2", len(list), err)
	}

	// Record 2 executed runs + 1 skipped run for loop stats check.
	fin1 := now.Add(2 * time.Second)
	if _, err := autoStore.RecordExecution(ctx, automations.Execution{
		ID:          "exec-1",
		RuleID:      "rule_coder_review",
		ProjectID:   "proj-1",
		TriggerKind: automations.TriggerTaskCompleted,
		EntityKey:   "thread:thr-1",
		ChainDepth:  0,
		Status:      automations.ExecExecuted,
		Summary:     "Queued reviewer",
		ThreadID:    "thr-1",
		StartedAt:   now.Add(-10 * time.Minute),
		FinishedAt:  &fin1,
	}); err != nil {
		t.Fatalf("record exec-1: %v", err)
	}
	if _, err := autoStore.RecordExecution(ctx, automations.Execution{
		ID:          "exec-2",
		RuleID:      "rule_coder_review",
		ProjectID:   "proj-1",
		TriggerKind: automations.TriggerTaskCompleted,
		EntityKey:   "thread:thr-1",
		ChainDepth:  1,
		Status:      automations.ExecSkippedCooldown,
		Reason:      "cooldown active",
		StartedAt:   now.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatalf("record exec-2: %v", err)
	}
	if _, err := autoStore.RecordExecution(ctx, automations.Execution{
		ID:          "exec-3",
		RuleID:      "rule_coder_review",
		ProjectID:   "proj-1",
		TriggerKind: automations.TriggerTaskCompleted,
		EntityKey:   "thread:thr-1",
		ChainDepth:  0,
		Status:      automations.ExecExecuted,
		StartedAt:   now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatalf("record exec-3: %v", err)
	}

	count, lastAt, err := autoStore.RecentRuleEntityStats(ctx, "rule_coder_review", "thread:thr-1", now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("recent stats: %v", err)
	}
	if count != 2 {
		t.Fatalf("executed count = %d, want 2", count)
	}
	if lastAt == nil || !lastAt.Equal(now.Add(-2*time.Minute)) {
		t.Fatalf("lastAt = %v, want %v", lastAt, now.Add(-2*time.Minute))
	}

	execs, err := autoStore.ListExecutions(ctx, "rule_coder_review", 10)
	if err != nil || len(execs) != 3 {
		t.Fatalf("list executions = (%d, %v), want 3", len(execs), err)
	}

	deleted, err := autoStore.DeleteRule(ctx, "rule_coder_review")
	if err != nil || !deleted {
		t.Fatalf("delete rule = (%v, %v)", deleted, err)
	}
}

func TestMigrationFromV9ToV10PreservesData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v9.db")
	v9Stmts := append([]string{}, schema.Version1Statements...)
	v9Stmts = append(v9Stmts, schema.Version2Statements...)
	v9Stmts = append(v9Stmts, schema.Version3Statements...)
	v9Stmts = append(v9Stmts, schema.Version4Statements...)
	v9Stmts = append(v9Stmts, schema.Version5Statements...)
	v9Stmts = append(v9Stmts, schema.Version6Statements...)
	v9Stmts = append(v9Stmts, schema.Version7Statements...)
	v9Stmts = append(v9Stmts, schema.Version8Statements...)
	v9Stmts = append(v9Stmts, schema.Version9Statements...)
	createDatabase(t, path, "9", v9Stmts)

	store, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open v9 db for migration to v10: %v", err)
	}
	defer store.Close()

	if got := schemaVersion(t, store.db); got != schema.Version {
		t.Fatalf("schema_version = %q, want %q", got, schema.Version)
	}
	assertCurrentSchema(t, store.db)
	if _, err := store.Automations().ListRules(ctx, ""); err != nil {
		t.Fatalf("automation_rules table unusable after v9->v10 migration: %v", err)
	}
}

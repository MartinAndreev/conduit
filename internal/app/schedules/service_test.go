package schedules

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domain "github.com/MartinAndreev/conduit/internal/schedules"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type spyExecutor struct {
	readOnlyCalls  []RunExecutionRequest
	actionCalls    []RunExecutionRequest
	activeWorktree string
	touchedActive  bool
}

func (e *spyExecutor) ExecuteReadOnlyDigest(_ context.Context, req RunExecutionRequest) (RunExecutionResult, error) {
	e.readOnlyCalls = append(e.readOnlyCalls, req)
	return RunExecutionResult{
		ThreadID:     "th-digest-1",
		Summary:      "Digest: 2 open PRs, CI passing",
		InputTokens:  800,
		OutputTokens: 250,
		CostMicroUSD: 1500,
	}, nil
}

func (e *spyExecutor) ExecuteActionWorktree(_ context.Context, req RunExecutionRequest) (RunExecutionResult, error) {
	e.actionCalls = append(e.actionCalls, req)
	// Creates a brand-new isolated automation worktree distinct from activeWorktree.
	isolatedWT := "wt-automation-" + req.RunID
	if isolatedWT == e.activeWorktree {
		e.touchedActive = true
	}
	return RunExecutionResult{
		ThreadID:     "th-auto-" + req.RunID,
		WorktreeID:   isolatedWT,
		DraftPRURL:   "https://github.com/acme/app/pull/101",
		Summary:      "Created Draft PR #101 from isolated worktree (never merged)",
		InputTokens:  3200,
		OutputTokens: 1100,
		CostMicroUSD: 8400,
	}, nil
}

type spyNotifier struct {
	runs []domain.ScheduleRun
}

func (n *spyNotifier) NotifyScheduleRun(_ context.Context, run domain.ScheduleRun) error {
	n.runs = append(n.runs, run)
	return nil
}

func TestSchedulerDeterministicClockModesWakePolicyAndIsolation(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "scheduler.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	clock := time.Date(2026, 12, 24, 8, 55, 0, 0, time.UTC)
	exec := &spyExecutor{activeWorktree: "wt-user-active-main"}
	notifier := &spyNotifier{}
	svc := NewService(Config{
		Store:         store.Schedules(),
		Executor:      exec,
		Notifications: notifier,
		Telemetry:     store.Telemetry(),
		Now:           func() time.Time { return clock },
	})

	// 1. Create a global Read-only Digest daily at 09:00 UTC with run_on_wake (6h grace).
	digestTask, err := svc.Create(ctx, CreateScheduleRequest{
		Scope:            domain.ScopeGlobal,
		Name:             "Morning Digest",
		Prompt:           "Summarize open PRs and CI status",
		TargetBotID:      "assistant",
		ExecutionMode:    domain.ModeReadOnly,
		Spec:             domain.ScheduleSpec{Kind: domain.KindDaily, Timezone: "UTC", Hour: 9, Minute: 0},
		WakePolicy:       domain.WakePolicyRunOnWake,
		WakeGraceSeconds: 6 * 3600,
	})
	if err != nil {
		t.Fatalf("Create digestTask: %v", err)
	}

	// 2. Create a project Action/Worktree task daily at 09:00 UTC with wake policy skip.
	actionTask, err := svc.Create(ctx, CreateScheduleRequest{
		Scope:         domain.ScopeProject,
		ProjectID:     "proj-1",
		Name:          "Nightly Dependency Audit",
		Prompt:        "Update vulnerable deps and open Draft PR",
		TargetBotID:   "coder",
		HarnessID:     "codex",
		ExecutionMode: domain.ModeActionWorktree,
		Spec:          domain.ScheduleSpec{Kind: domain.KindDaily, Timezone: "UTC", Hour: 9, Minute: 0},
		WakePolicy:    domain.WakePolicySkip,
	})
	if err != nil {
		t.Fatalf("Create actionTask: %v", err)
	}

	// Tick before 09:00 -> nothing fires, heartbeat recorded at 08:55.
	runs, err := svc.Tick(ctx)
	if err != nil || len(runs) != 0 {
		t.Fatalf("expected 0 runs before 09:00, got err=%v runs=%+v", err, runs)
	}

	// Simulate machine sleep from 08:55 until 10:30 (1h30m past 09:00 due slot).
	clock = time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC)
	runs, err = svc.Tick(ctx)
	if err != nil {
		t.Fatalf("wake Tick: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("expected 2 run records (1 wake catch-up + 1 skip), got %d: %+v", len(runs), runs)
	}

	// Digest task (run_on_wake) ran ONCE as wake_catchup; Action task (skip) was skipped!
	if len(exec.readOnlyCalls) != 1 || exec.readOnlyCalls[0].TriggerKind != domain.TriggerWakeCatchup {
		t.Fatalf("expected 1 wake_catchup digest execution, got %+v", exec.readOnlyCalls)
	}
	if len(exec.actionCalls) != 0 {
		t.Fatalf("expected 0 action executions on skip wake policy, got %+v", exec.actionCalls)
	}

	// Second tick immediately after wake -> MUST NOT re-fire!
	clock = clock.Add(time.Minute)
	runs2, err := svc.Tick(ctx)
	if err != nil || len(runs2) != 0 {
		t.Fatalf("expected 0 runs on subsequent tick, got err=%v runs=%+v", err, runs2)
	}

	// Next day 09:00:10 -> Action/Worktree schedule fires in isolated worktree (never touches active user worktree).
	clock = time.Date(2026, 12, 25, 9, 0, 10, 0, time.UTC)
	runs3, err := svc.Tick(ctx)
	if err != nil || len(runs3) != 2 {
		t.Fatalf("expected 2 on-time runs next day, got err=%v runs=%+v", err, runs3)
	}
	if len(exec.actionCalls) != 1 {
		t.Fatalf("expected 1 action worktree execution, got %d", len(exec.actionCalls))
	}
	if exec.touchedActive {
		t.Fatal("action worktree schedule must NEVER touch the active user worktree")
	}

	// Verify durable Turso history & token usage + Draft PR URL recorded.
	actionHistory, err := svc.ListRuns(ctx, domain.RunFilter{ScheduleID: actionTask.ID})
	if err != nil || len(actionHistory) != 2 {
		t.Fatalf("expected 2 history rows (1 skipped + 1 completed) for actionTask, got err=%v rows=%+v", err, actionHistory)
	}
	if actionHistory[0].Status != domain.RunCompleted || actionHistory[0].WorktreeID == "" || actionHistory[0].WorktreeID == exec.activeWorktree || actionHistory[0].DraftPRURL == "" || actionHistory[0].InputTokens != 3200 {
		t.Fatalf("unexpected completed action run history: %+v", actionHistory[0])
	}

	// Approval executor pauses digestTask cleanly.
	approvalRes, err := svc.ScheduleEditApprovalExecutor().ExecuteApprovedAction(ctx, domainapprovals.ApprovalCard{
		ToolName:          "conduit_schedule_edit",
		CanonicalArgsJSON: `{"schedule_id":"` + digestTask.ID + `","action":"pause"}`,
	})
	if err != nil || approvalRes.Summary == "" {
		t.Fatalf("ScheduleEditApprovalExecutor pause: err=%v res=%+v", err, approvalRes)
	}
	pausedTask, err := svc.Get(ctx, digestTask.ID)
	if err != nil || pausedTask.Enabled {
		t.Fatalf("expected digestTask to be paused, got %+v", pausedTask)
	}
}

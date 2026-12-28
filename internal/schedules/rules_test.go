package schedules

import (
	"testing"
	"time"
)

func TestComputeNextOccurrenceTimezonesDSTAndLeapYear(t *testing.T) {
	t.Run("leap year monthly clamping Feb 29 vs Feb 28", func(t *testing.T) {
		spec := ScheduleSpec{Kind: KindMonthly, Timezone: "UTC", DayOfMonth: 31, Hour: 9, Minute: 0}
		// 2028 is a leap year -> Feb has 29 days.
		afterLeap := time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)
		next, ok, err := ComputeNextOccurrence(spec, afterLeap)
		if err != nil || !ok {
			t.Fatalf("ComputeNextOccurrence leap: err=%v ok=%v", err, ok)
		}
		wantLeap := time.Date(2028, 2, 29, 9, 0, 0, 0, time.UTC)
		if !next.Equal(wantLeap) {
			t.Fatalf("expected %s on leap year, got %s", wantLeap, next)
		}

		// 2027 is non-leap -> Feb has 28 days.
		afterNonLeap := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
		next2, ok2, err2 := ComputeNextOccurrence(spec, afterNonLeap)
		if err2 != nil || !ok2 {
			t.Fatalf("ComputeNextOccurrence non-leap: err=%v ok=%v", err2, ok2)
		}
		wantNonLeap := time.Date(2027, 2, 28, 9, 0, 0, 0, time.UTC)
		if !next2.Equal(wantNonLeap) {
			t.Fatalf("expected %s on non-leap year, got %s", wantNonLeap, next2)
		}
	})

	t.Run("yearly Feb 29 clamps gracefully on non-leap year", func(t *testing.T) {
		spec := ScheduleSpec{Kind: KindYearly, Timezone: "UTC", Month: 2, DayOfMonth: 29, Hour: 8, Minute: 30}
		after := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
		next, ok, err := ComputeNextOccurrence(spec, after)
		if err != nil || !ok {
			t.Fatalf("yearly: err=%v ok=%v", err, ok)
		}
		want := time.Date(2027, 2, 28, 8, 30, 0, 0, time.UTC)
		if !next.Equal(want) {
			t.Fatalf("expected %s, got %s", want, next)
		}
	})

	t.Run("timezone Europe/Sofia DST spring forward", func(t *testing.T) {
		// In Europe/Sofia, clocks spring forward on last Sunday of March (2026-03-29 03:00 -> 04:00, UTC+2 -> UTC+3).
		spec := ScheduleSpec{Kind: KindDaily, Timezone: "Europe/Sofia", Hour: 9, Minute: 0}
		beforeDST := time.Date(2026, 3, 28, 10, 0, 0, 0, time.UTC) // Saturday 12:00 EET
		next, ok, err := ComputeNextOccurrence(spec, beforeDST)
		if err != nil || !ok {
			t.Fatalf("DST daily: err=%v ok=%v", err, ok)
		}
		// Sunday 09:00 EEST (UTC+3) = 06:00 UTC!
		want := time.Date(2026, 3, 29, 6, 0, 0, 0, time.UTC)
		if !next.Equal(want) {
			t.Fatalf("expected 09:00 EEST = %s, got %s", want, next)
		}
	})

	t.Run("cron weekdays 09:30 in America/New_York", func(t *testing.T) {
		spec := ScheduleSpec{Kind: KindCron, Timezone: "America/New_York", CronExpr: "30 9 * * 1-5"}
		// Friday 2026-12-25 15:00 UTC = 10:00 EST -> next weekday is Monday 2026-12-28 09:30 EST = 14:30 UTC.
		after := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
		next, ok, err := ComputeNextOccurrence(spec, after)
		if err != nil || !ok {
			t.Fatalf("cron: err=%v ok=%v", err, ok)
		}
		want := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)
		if !next.Equal(want) {
			t.Fatalf("expected %s, got %s", want, next)
		}
	})
}

func TestDecideScheduleDueAndMissedRunPolicy(t *testing.T) {
	dueAt := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	baseTask := ScheduledTask{
		ID:               "sched-1",
		Scope:            ScopeGlobal,
		Name:             "Morning Digest",
		Prompt:           "Summarize open PRs",
		TargetBotID:      "assistant",
		ExecutionMode:    ModeReadOnly,
		Spec:             ScheduleSpec{Kind: KindDaily, Timezone: "UTC", Hour: 9, Minute: 0},
		WakeGraceSeconds: 6 * 3600,
		Enabled:          true,
		NextRunAt:        &dueAt,
	}

	t.Run("on-time due run fires normally", func(t *testing.T) {
		dec := DecideScheduleDue(DueFacts{
			Task:          baseTask,
			Now:           dueAt.Add(20 * time.Second),
			LastHeartbeat: dueAt.Add(-10 * time.Second),
		})
		if dec.Kind != DueRunNow || dec.TriggerKind != TriggerScheduled {
			t.Fatalf("expected DueRunNow, got %+v", dec)
		}
		wantNext := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
		if dec.NextRunAt == nil || !dec.NextRunAt.Equal(wantNext) {
			t.Fatalf("expected next=%s, got %v", wantNext, dec.NextRunAt)
		}
	})

	t.Run("missed run with wake policy skip skips and advances into future", func(t *testing.T) {
		task := baseTask
		task.WakePolicy = WakePolicySkip
		wakeNow := dueAt.Add(3 * time.Hour)
		dec := DecideScheduleDue(DueFacts{
			Task:          task,
			Now:           wakeNow,
			LastHeartbeat: dueAt.Add(-30 * time.Minute),
		})
		if dec.Kind != DueMissedSkip {
			t.Fatalf("expected DueMissedSkip, got %+v", dec)
		}
		if dec.NextRunAt == nil || !dec.NextRunAt.After(wakeNow) {
			t.Fatalf("expected future NextRunAt after %s, got %v", wakeNow, dec.NextRunAt)
		}
	})

	t.Run("missed run with run_on_wake inside grace runs once and advances past now", func(t *testing.T) {
		task := baseTask
		task.WakePolicy = WakePolicyRunOnWake
		wakeNow := dueAt.Add(2 * time.Hour)
		dec := DecideScheduleDue(DueFacts{
			Task:          task,
			Now:           wakeNow,
			LastHeartbeat: dueAt.Add(-1 * time.Hour),
		})
		if dec.Kind != DueMissedRunOnWake || dec.TriggerKind != TriggerWakeCatchup {
			t.Fatalf("expected DueMissedRunOnWake, got %+v", dec)
		}
		wantNext := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
		if dec.NextRunAt == nil || !dec.NextRunAt.Equal(wantNext) {
			t.Fatalf("expected single catchup + next=%s, got %v", wantNext, dec.NextRunAt)
		}
	})

	t.Run("missed run with run_on_wake past grace expires to skip", func(t *testing.T) {
		task := baseTask
		task.WakePolicy = WakePolicyRunOnWake
		wakeNow := dueAt.Add(10 * time.Hour) // grace is 6h
		dec := DecideScheduleDue(DueFacts{
			Task:          task,
			Now:           wakeNow,
			LastHeartbeat: dueAt.Add(-1 * time.Hour),
		})
		if dec.Kind != DueMissedSkip {
			t.Fatalf("expected DueMissedSkip when past grace, got %+v", dec)
		}
	})

	t.Run("one-shot schedule disables after firing", func(t *testing.T) {
		oneShot := baseTask
		oneShot.Spec = ScheduleSpec{Kind: KindOnce, Timezone: "UTC", RunAt: &dueAt}
		dec := DecideScheduleDue(DueFacts{Task: oneShot, Now: dueAt.Add(5 * time.Second)})
		if dec.Kind != DueRunNow || !dec.DisableAfter || dec.NextRunAt != nil {
			t.Fatalf("expected one-shot DisableAfter=true & nil NextRunAt, got %+v", dec)
		}
	})

	t.Run("action_worktree rejected on global scope", func(t *testing.T) {
		dec := DecideScheduleWrite(WriteFacts{
			Scope:         ScopeGlobal,
			Name:          "Bad global action",
			Prompt:        "Edit files",
			ExecutionMode: ModeActionWorktree,
			Spec:          ScheduleSpec{Kind: KindDaily, Timezone: "UTC", Hour: 9, Minute: 0},
		})
		if dec.Kind != DecisionInvalid {
			t.Fatalf("expected global action_worktree rejection, got %+v", dec)
		}
	})
}

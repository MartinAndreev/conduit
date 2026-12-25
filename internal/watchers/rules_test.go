package watchers

import (
	"testing"
	"time"
)

func TestDecideCreateWatcherValidationAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)

	// Valid timer watcher defaults TargetBotID to RequestedByBotID.
	dec := DecideCreateWatcher(CreateFacts{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "@coder",
		Kind:             KindTimer,
		DelaySeconds:     120,
		Prompt:           "Check staging health",
		Now:              now,
	})
	if !dec.Allowed {
		t.Fatalf("expected allowed timer watcher, got reason=%q", dec.Reason)
	}
	if dec.Normalized.TargetBotID != "coder" {
		t.Fatalf("expected default target coder, got %q", dec.Normalized.TargetBotID)
	}
	if dec.Normalized.RunAt == nil || !dec.Normalized.RunAt.Equal(now.Add(120*time.Second)) {
		t.Fatalf("unexpected RunAt: %v", dec.Normalized.RunAt)
	}

	// Rejects timer below minimum delay.
	tooSoon := DecideCreateWatcher(CreateFacts{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "coder",
		Kind:             KindTimer,
		DelaySeconds:     1,
		Prompt:           "too fast",
		Now:              now,
	})
	if tooSoon.Allowed {
		t.Fatal("expected delay < 5s to be rejected")
	}

	// Valid PR CI watcher defaults condition to finished.
	prDec := DecideCreateWatcher(CreateFacts{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "reviewer",
		Kind:             KindPRCI,
		PRNumber:         44,
		Prompt:           "Summarize CI result on PR #44",
		Now:              now,
	})
	if !prDec.Allowed || prDec.Normalized.CICondition != CIFinished {
		t.Fatalf("unexpected PR CI decision: %+v", prDec)
	}

	// Enforces active per-thread cap.
	capped := DecideCreateWatcher(CreateFacts{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "coder",
		Kind:             KindTimer,
		DelaySeconds:     60,
		Prompt:           "overflow",
		ActiveInThread:   MaxActivePerThread,
		Now:              now,
	})
	if capped.Allowed || !capped.LimitReached {
		t.Fatalf("expected LimitReached, got %+v", capped)
	}
}

func TestDecidePRCIEvalRespectsConditionAndPause(t *testing.T) {
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	w := Watcher{
		Kind:        KindPRCI,
		PRNumber:    44,
		CICondition: CIFailed,
		Status:      StatusActive,
		ExpiresAt:   now.Add(time.Hour),
	}

	if got := DecidePRCIEval(w, "pending", now, false); got.Action != EvalNoop {
		t.Fatalf("expected noop on pending, got %+v", got)
	}
	if got := DecidePRCIEval(w, "passing", now, false); got.Action != EvalNoop {
		t.Fatalf("expected noop on passing when watching failed, got %+v", got)
	}
	if got := DecidePRCIEval(w, "failing", now, true); got.Action != EvalHoldPaused {
		t.Fatalf("expected hold_paused when thread paused, got %+v", got)
	}
	if got := DecidePRCIEval(w, "failing", now, false); got.Action != EvalFire {
		t.Fatalf("expected fire on failing, got %+v", got)
	}
	if got := DecidePRCIEval(w, "failing", now.Add(2*time.Hour), false); got.Action != EvalExpire {
		t.Fatalf("expected expire past TTL, got %+v", got)
	}
}

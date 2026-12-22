package rules

import (
	"testing"
	"time"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

func TestDecideDeferTask(t *testing.T) {
	now := time.Date(2026, 12, 22, 19, 0, 0, 0, time.UTC)

	d := DecideDeferTask(DeferTaskFacts{
		Now:                 now,
		ProjectID:           "proj-1",
		ThreadID:            "thread-1",
		RequestedByActor:    ActorBot,
		RequestedByID:       "assistant",
		TriggerKind:         TriggerAfterBotTurn,
		TriggerBotID:        "@coder",
		TargetBotID:         "@reviewer",
		Prompt:              "Review the latest changes from @coder",
		CurrentPendingCount: 0,
	})
	if d.Kind != DeferAllowed || d.TriggerBotID != "coder" || d.TargetBotID != "reviewer" {
		t.Fatalf("expected DeferAllowed coder->reviewer, got %+v", d)
	}

	// Self-trigger loop rejected.
	selfLoop := DecideDeferTask(DeferTaskFacts{
		Now:              now,
		ProjectID:        "proj-1",
		ThreadID:         "thread-1",
		RequestedByActor: ActorBot,
		RequestedByID:    "assistant",
		TriggerKind:      TriggerAfterBotTurn,
		TriggerBotID:     "coder",
		TargetBotID:      "coder",
		Prompt:           "loop forever",
	})
	if selfLoop.Kind != DeferInvalidFacts {
		t.Fatalf("expected DeferInvalidFacts for self-trigger loop, got %+v", selfLoop)
	}

	// Valid at_time task.
	runAt := now.Add(15 * time.Minute)
	timed := DecideDeferTask(DeferTaskFacts{
		Now:              now,
		ProjectID:        "proj-1",
		ThreadID:         "thread-1",
		RequestedByActor: ActorHuman,
		RequestedByID:    "martin",
		TriggerKind:      TriggerAtTime,
		RunAt:            &runAt,
		TargetBotID:      "tester",
		Prompt:           "Run smoke verification",
	})
	if timed.Kind != DeferAllowed || timed.TargetBotID != "tester" {
		t.Fatalf("expected DeferAllowed for at_time, got %+v", timed)
	}

	// Past run_at rejected.
	past := now.Add(-time.Minute)
	pastDec := DecideDeferTask(DeferTaskFacts{
		Now:              now,
		ProjectID:        "proj-1",
		ThreadID:         "thread-1",
		RequestedByActor: ActorHuman,
		RequestedByID:    "martin",
		TriggerKind:      TriggerAtTime,
		RunAt:            &past,
		TargetBotID:      "tester",
		Prompt:           "too late",
	})
	if pastDec.Kind != DeferInvalidFacts {
		t.Fatalf("expected DeferInvalidFacts for past run_at, got %+v", pastDec)
	}

	// Pending limit enforced.
	limited := DecideDeferTask(DeferTaskFacts{
		Now:                 now,
		ProjectID:           "proj-1",
		ThreadID:            "thread-1",
		RequestedByActor:    ActorBot,
		RequestedByID:       "assistant",
		TriggerKind:         TriggerAfterBotTurn,
		TriggerBotID:        "coder",
		TargetBotID:         "reviewer",
		Prompt:              "review",
		CurrentPendingCount: MaxPendingTasksPerThread,
	})
	if limited.Kind != DeferLimitReached {
		t.Fatalf("expected DeferLimitReached, got %+v", limited)
	}
}

func TestDecideDeferredTrigger(t *testing.T) {
	now := time.Date(2026, 12, 22, 19, 10, 0, 0, time.UTC)
	pastDue := now.Add(-time.Minute)
	futureDue := now.Add(5 * time.Minute)

	cases := []struct {
		name  string
		facts DeferredTriggerFacts
		want  TriggerDecisionKind
	}{
		{
			name: "after_bot_turn matches success and dispatches",
			facts: DeferredTriggerFacts{
				Now:             now,
				TaskStatus:      StatusPending,
				TriggerKind:     TriggerAfterBotTurn,
				TriggerBotID:    botsrules.BotID("coder"),
				EventBotID:      botsrules.BotID("coder"),
				EventBotSuccess: true,
				EventIsBotTurn:  true,
			},
			want: TriggerDispatchNow,
		},
		{
			name: "after_bot_turn cancels on trigger bot failure",
			facts: DeferredTriggerFacts{
				Now:             now,
				TaskStatus:      StatusPending,
				TriggerKind:     TriggerAfterBotTurn,
				TriggerBotID:    botsrules.BotID("coder"),
				EventBotID:      botsrules.BotID("coder"),
				EventBotSuccess: false,
				EventIsBotTurn:  true,
			},
			want: TriggerCancelOnBotFailure,
		},
		{
			name: "after_bot_turn holds when thread is paused",
			facts: DeferredTriggerFacts{
				Now:             now,
				TaskStatus:      StatusPending,
				TriggerKind:     TriggerAfterBotTurn,
				TriggerBotID:    botsrules.BotID("coder"),
				EventBotID:      botsrules.BotID("coder"),
				EventBotSuccess: true,
				EventIsBotTurn:  true,
				ThreadPaused:    true,
			},
			want: TriggerHoldPaused,
		},
		{
			name: "after_bot_turn ignores unrelated bot",
			facts: DeferredTriggerFacts{
				Now:             now,
				TaskStatus:      StatusPending,
				TriggerKind:     TriggerAfterBotTurn,
				TriggerBotID:    botsrules.BotID("coder"),
				EventBotID:      botsrules.BotID("architect"),
				EventBotSuccess: true,
				EventIsBotTurn:  true,
			},
			want: TriggerNotMatched,
		},
		{
			name: "waiting_resume dispatches when resumed and unpaused",
			facts: DeferredTriggerFacts{
				Now:           now,
				TaskStatus:    StatusWaitingResume,
				TriggerKind:   TriggerAfterBotTurn,
				TriggerBotID:  botsrules.BotID("coder"),
				EventIsResume: true,
			},
			want: TriggerDispatchNow,
		},
		{
			name: "waiting_resume stays held if global pause still active",
			facts: DeferredTriggerFacts{
				Now:           now,
				TaskStatus:    StatusWaitingResume,
				TriggerKind:   TriggerAfterBotTurn,
				TriggerBotID:  botsrules.BotID("coder"),
				EventIsResume: true,
				GlobalPaused:  true,
			},
			want: TriggerHoldPaused,
		},
		{
			name: "at_time dispatches when due",
			facts: DeferredTriggerFacts{
				Now:         now,
				TaskStatus:  StatusPending,
				TriggerKind: TriggerAtTime,
				RunAt:       &pastDue,
			},
			want: TriggerDispatchNow,
		},
		{
			name: "at_time holds when due during global pause",
			facts: DeferredTriggerFacts{
				Now:          now,
				TaskStatus:   StatusPending,
				TriggerKind:  TriggerAtTime,
				RunAt:        &pastDue,
				GlobalPaused: true,
			},
			want: TriggerHoldPaused,
		},
		{
			name: "at_time does not fire before run_at",
			facts: DeferredTriggerFacts{
				Now:         now,
				TaskStatus:  StatusPending,
				TriggerKind: TriggerAtTime,
				RunAt:       &futureDue,
			},
			want: TriggerNotMatched,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideDeferredTrigger(tc.facts)
			if got.Kind != tc.want {
				t.Fatalf("got %q (%s), want %q", got.Kind, got.Reason, tc.want)
			}
		})
	}
}

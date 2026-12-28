package execution

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func mustProviderEvent(t *testing.T, turnID provider.AdapterTurnID, seq uint64, body provider.EventBody) provider.ProviderEvent {
	t.Helper()
	env := provider.EventEnvelope{
		EventID:    provider.EventID("ev"),
		Session:    provider.SessionRef{AdapterSessionID: "sess-1"},
		AdapterSeq: seq,
	}
	if turnID != "" {
		env.Turn = provider.Some(provider.TurnRef{AdapterTurnID: turnID})
	}
	ev, err := provider.NewProviderEvent(env, body)
	if err != nil {
		t.Fatalf("NewProviderEvent: %v", err)
	}
	return ev
}

func TestTextAssemblerPrefersFinalPhaseOverCommentary(t *testing.T) {
	asm := NewTextAssembler("turn-1")
	asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
		Phase: provider.AssistantCommentary,
		Update: provider.TextSegmentUpdate{
			ItemID: "item-1", SegmentID: "text", Text: "thinking aloud", Mode: provider.UpdateSnapshot, Version: 1,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.AssistantTextEvent{
		Phase: provider.AssistantPhaseUnknown,
		Update: provider.TextSegmentUpdate{
			ItemID: "item-2", SegmentID: "text", Text: "hello ", Mode: provider.UpdateDelta, Version: 1, ByteOffset: 0,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 3, provider.AssistantTextEvent{
		Phase: provider.AssistantFinal,
		Update: provider.TextSegmentUpdate{
			ItemID: "item-2", SegmentID: "text", Text: "hello world", Mode: provider.UpdateSnapshot, Version: 2,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 4, provider.TurnStateEvent{
		Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
	}))

	got := DecideFinalReport(asm.Facts())
	if got.Kind != ReportFinalPhase || got.Text != "hello world" || got.ItemID != "item-2" || !got.Complete() {
		t.Fatalf("DecideFinalReport = %+v", got)
	}
	if ext := DecidePostTurnExtraction(got); ext.Kind != ExtractionRun {
		t.Fatalf("DecidePostTurnExtraction = %+v, want run", ext)
	}
}

func TestTextAssemblerFallsBackToLastNonCommentaryItemAndIgnoresOtherTurns(t *testing.T) {
	asm := NewTextAssembler("turn-1")
	asm.Observe(mustProviderEvent(t, "turn-other", 1, provider.AssistantTextEvent{
		Phase: provider.AssistantFinal,
		Update: provider.TextSegmentUpdate{
			ItemID: "other", SegmentID: "text", Text: "wrong turn", Mode: provider.UpdateSnapshot, Version: 1,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.AssistantTextEvent{
		Phase: provider.AssistantPhaseUnknown,
		Update: provider.TextSegmentUpdate{
			ItemID: "item-1", SegmentID: "text", Text: "part1-", Mode: provider.UpdateDelta, Version: 1, ByteOffset: 0,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 3, provider.AssistantTextEvent{
		Phase: provider.AssistantPhaseUnknown,
		Update: provider.TextSegmentUpdate{
			ItemID: "item-1", SegmentID: "text", Text: "part2", Mode: provider.UpdateDelta, BaseVersion: provider.Some[uint64](1), Version: 2, ByteOffset: 6,
		},
	}))
	asm.Observe(mustProviderEvent(t, "turn-1", 4, provider.TurnStateEvent{
		Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "end_turn",
	}))

	got := DecideFinalReport(asm.Facts())
	if got.Kind != ReportLastAssistantItem || got.Text != "part1-part2" || !got.Complete() {
		t.Fatalf("DecideFinalReport = %+v", got)
	}
}

func TestTextAssemblerDetectsTruncationRecoveryAndIncompleteReports(t *testing.T) {
	t.Run("truncated snapshot recovers on complete snapshot", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "partial", Mode: provider.UpdateSnapshot, Version: 1, Truncated: true,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "full report", Mode: provider.UpdateSnapshot, Version: 2, Truncated: false,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 3, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		got := DecideFinalReport(asm.Facts())
		if got.Kind != ReportLastAssistantItem || got.Text != "full report" {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("unrecovered truncation marks incomplete and skips extraction", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "cut", Mode: provider.UpdateDelta, Version: 1, ByteOffset: 0, Truncated: true,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		got := DecideFinalReport(asm.Facts())
		if got.Kind != ReportIncomplete || got.Complete() {
			t.Fatalf("got = %+v, want ReportIncomplete", got)
		}
		if ext := DecidePostTurnExtraction(got); ext.Kind != ExtractionSkip {
			t.Fatalf("DecidePostTurnExtraction = %+v, want skip", ext)
		}
	})

	t.Run("delta offset mismatch marks incomplete", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "abc", Mode: provider.UpdateDelta, Version: 1, ByteOffset: 0,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "xyz", Mode: provider.UpdateDelta, Version: 2, ByteOffset: 10,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 3, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		if got := DecideFinalReport(asm.Facts()); got.Kind != ReportIncomplete {
			t.Fatalf("got = %+v, want ReportIncomplete", got)
		}
	})

	t.Run("event gap marks incomplete", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.EventGapEvent{Cause: "overflow"}))
		asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.AssistantTextEvent{
			Phase: provider.AssistantFinal,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "final", Mode: provider.UpdateSnapshot, Version: 1,
			},
		}))
		asm.Observe(mustProviderEvent(t, "turn-1", 3, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		if got := DecideFinalReport(asm.Facts()); got.Kind != ReportIncomplete {
			t.Fatalf("got = %+v, want ReportIncomplete", got)
		}
	})

	t.Run("turn lost returns ReportTurnIncomplete", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnLost, TerminalReason: "transport_lost",
		}))
		if got := DecideFinalReport(asm.Facts()); got.Kind != ReportTurnIncomplete || !asm.Terminal() {
			t.Fatalf("got = %+v terminal=%v", got, asm.Terminal())
		}
	})
}

func TestTextAssemblerHandlesOpenCodeIdleFailedTerminalReasonsAndUncorrelatedEvents(t *testing.T) {
	t.Run("session idle stops observation without enabling extraction", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
			Phase: provider.AssistantPhaseUnknown,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "s1", Text: "opencode reply", Mode: provider.UpdateSnapshot, Version: 1,
			},
		}))
		asm.Observe(mustProviderEvent(t, "", 2, provider.SessionStateEvent{
			Previous: provider.SessionOpen, Current: provider.SessionIdleObserved, NativeStatus: "idle",
		}))
		if !asm.Terminal() {
			t.Fatal("expected Terminal() == true on SessionIdleObserved")
		}
		got := DecideFinalReport(asm.Facts())
		if got.Kind != ReportSessionIdle || got.Text != "opencode reply" || got.Complete() {
			t.Fatalf("got = %+v, want ReportSessionIdle (not complete)", got)
		}
		if !got.HasReply() {
			t.Fatal("the text of an idle session is the bot's answer")
		}
		if ext := DecidePostTurnExtraction(got); ext.Kind != ExtractionSkip {
			t.Fatalf("extraction = %+v, want skip", ext)
		}
	})

	t.Run("session lost returns ReportTurnIncomplete", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "", 1, provider.SessionStateEvent{
			Previous: provider.SessionOpen, Current: provider.SessionLost, NativeStatus: "crashed",
		}))
		if !asm.Terminal() {
			t.Fatal("expected Terminal() == true on SessionLost")
		}
		if got := DecideFinalReport(asm.Facts()); got.Kind != ReportTurnIncomplete {
			t.Fatalf("got = %+v, want ReportTurnIncomplete", got)
		}
	})

	for _, badReason := range []string{"failed", "interrupted", "cancelled", "max_tokens", "refusal", "error", "unknown", "error_max_turns", ""} {
		t.Run("non-success terminal reason "+badReason, func(t *testing.T) {
			asm := NewTextAssembler("turn-1")
			asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.AssistantTextEvent{
				Phase: provider.AssistantFinal,
				Update: provider.TextSegmentUpdate{
					ItemID: "i1", SegmentID: "s1", Text: "partial before fail", Mode: provider.UpdateSnapshot, Version: 1,
				},
			}))
			asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.TurnStateEvent{
				Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: badReason,
			}))
			got := DecideFinalReport(asm.Facts())
			if got.Kind != ReportTurnIncomplete || got.Complete() {
				t.Fatalf("reason %q: got = %+v, want ReportTurnIncomplete", badReason, got)
			}
			if ext := DecidePostTurnExtraction(got); ext.Kind != ExtractionSkip {
				t.Fatalf("reason %q: extraction = %+v, want skip", badReason, ext)
			}
		})
	}

	t.Run("native_turn_error warning invalidates completed turn", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "turn-1", 1, provider.ProtocolWarningEvent{Code: "native_turn_error"}))
		asm.Observe(mustProviderEvent(t, "turn-1", 2, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		if got := DecideFinalReport(asm.Facts()); got.Kind != ReportTurnIncomplete {
			t.Fatalf("got = %+v, want ReportTurnIncomplete", got)
		}
	})

	t.Run("uncorrelated events with Turn=None are ignored for turn-scoped assembler", func(t *testing.T) {
		asm := NewTextAssembler("turn-1")
		asm.Observe(mustProviderEvent(t, "", 1, provider.AssistantTextEvent{
			Phase: provider.AssistantFinal,
			Update: provider.TextSegmentUpdate{
				ItemID: "uncorr", SegmentID: "s1", Text: "must be ignored", Mode: provider.UpdateSnapshot, Version: 1,
			},
		}))
		asm.Observe(mustProviderEvent(t, "", 2, provider.TurnStateEvent{
			Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
		}))
		if asm.Terminal() || len(asm.Facts().Items) != 0 {
			t.Fatalf("uncorrelated events leaked into turn-1: terminal=%v items=%+v", asm.Terminal(), asm.Facts().Items)
		}
	})
}

func TestIdleSessionHasAReplyOnlyWhenItsTextIsWhole(t *testing.T) {
	text := []AssembledItem{{ItemID: "i1", Text: "done"}}
	tests := []struct {
		name  string
		facts FinalReportFacts
		kind  FinalReportKind
		reply bool
	}{
		{"whole text", FinalReportFacts{SessionIdleObserved: true, Items: text}, ReportSessionIdle, true},
		{"no text", FinalReportFacts{SessionIdleObserved: true}, ReportSessionIdle, false},
		{"truncated text", FinalReportFacts{SessionIdleObserved: true, Items: []AssembledItem{{ItemID: "i1", Text: "do", Incomplete: true}}}, ReportIncomplete, false},
		{"event gap", FinalReportFacts{SessionIdleObserved: true, EventGapSeen: true, Items: text}, ReportIncomplete, false},
		{"native error", FinalReportFacts{SessionIdleObserved: true, NativeTurnErrorSeen: true, Items: text}, ReportTurnIncomplete, false},
		{"lost session", FinalReportFacts{SessionIdleObserved: true, SessionLost: true, Items: text}, ReportTurnIncomplete, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecideFinalReport(tt.facts)
			if got.Kind != tt.kind || got.HasReply() != tt.reply || got.Complete() {
				t.Fatalf("report = %+v, reply = %v", got, got.HasReply())
			}
		})
	}
}

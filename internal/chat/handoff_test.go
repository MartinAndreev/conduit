package chat

import (
	"errors"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/configuration"
)

func TestValidateModelSelection(t *testing.T) {
	supported := []configuration.HarnessID{
		configuration.Claude,
		configuration.Codex,
		configuration.OpenCode,
		configuration.Antigravity,
	}

	got, err := ValidateModelSelection(ModelSelection{
		HarnessID: "CLAUDE",
		ModelID:   " claude-opus-4-6 ",
		Variant:   " HIGH ",
		SpeedMode: " FAST ",
	}, supported)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.HarnessID != configuration.Claude || got.ModelID != "claude-opus-4-6" || got.Variant != "high" || got.SpeedMode != "fast" {
		t.Fatalf("unexpected normalized selection: %+v", got)
	}

	// Extended Codex levels (ultra / persistent), ultrafast speed mode, and custom context window validate cleanly.
	codexGot, err := ValidateModelSelection(ModelSelection{
		HarnessID:           configuration.Codex,
		ModelID:             "gpt-6.3-astra",
		Variant:             "persistent",
		SpeedMode:           "ultrafast",
		ContextWindowTokens: 400_000,
	}, supported)
	if err != nil || codexGot.Variant != "persistent" || codexGot.SpeedMode != "ultrafast" || codexGot.ContextWindowTokens != 400_000 {
		t.Fatalf("expected persistent+ultrafast+400k to validate, got (%+v, %v)", codexGot, err)
	}
	if label := FormatModelSelection(codexGot); !strings.Contains(label, "400k") {
		t.Fatalf("expected formatted model selection to include 400k, got %q", label)
	}

	// Reject out-of-range context window cap (<100k).
	if _, err := ValidateModelSelection(ModelSelection{
		HarnessID:           configuration.Claude,
		ModelID:             "claude-opus-5-6",
		ContextWindowTokens: 50_000,
	}, supported); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for context_window_tokens < 100k, got %v", err)
	}

	// OpenCode requires provider_id.
	if _, err := ValidateModelSelection(ModelSelection{
		HarnessID: configuration.OpenCode,
		ModelID:   "gpt-5",
	}, supported); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for opencode without provider_id, got %v", err)
	}

	// Reject unsupported effort variant.
	if _, err := ValidateModelSelection(ModelSelection{
		HarnessID: configuration.Codex,
		ModelID:   "gpt-5.3-codex",
		Variant:   "turbo",
	}, supported); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for invalid variant, got %v", err)
	}

	// Reject unsupported harness.
	if _, err := ValidateModelSelection(ModelSelection{
		HarnessID: "unknown-harness",
		ModelID:   "m1",
	}, supported); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for unsupported harness, got %v", err)
	}
}

func TestBuildModelHandoffSummary_IsolationAndContent(t *testing.T) {
	dmConv := Conversation{
		ID:        "dm_1",
		Mode:      ModeThreadDM,
		ProjectID: "proj_1",
		ThreadID:  "thr_1",
		DMBotID:   bots.BotID("backend"),
	}

	// Reject group conversations.
	if _, err := BuildModelHandoffSummary(HandoffSummaryRequest{
		Conversation:   Conversation{ID: "grp_1", Mode: ModeGroup, ProjectID: "proj_1", ThreadID: "thr_1"},
		RecipientBotID: "backend",
		To:             ModelSelection{HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex", Variant: "high"},
	}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest for group chat, got %v", err)
	}

	// Fail closed on wrong recipient bot.
	if _, err := BuildModelHandoffSummary(HandoffSummaryRequest{
		Conversation:   dmConv,
		RecipientBotID: "frontend",
		To:             ModelSelection{HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"},
	}); !errors.Is(err, ErrIsolationViolation) {
		t.Fatalf("expected ErrIsolationViolation for mismatched bot, got %v", err)
	}

	// Fail closed on cross-conversation message leak.
	if _, err := BuildModelHandoffSummary(HandoffSummaryRequest{
		Conversation:   dmConv,
		RecipientBotID: "backend",
		To:             ModelSelection{HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"},
		RecentMessages: []Message{{ID: "m1", ConversationID: "other_conv", Sequence: 1, Content: "secret"}},
	}); !errors.Is(err, ErrIsolationViolation) {
		t.Fatalf("expected ErrIsolationViolation for foreign message, got %v", err)
	}

	// Valid handoff includes compaction + post-compaction highlights + transition header.
	summary, err := BuildModelHandoffSummary(HandoffSummaryRequest{
		Conversation:   dmConv,
		RecipientBotID: "backend",
		From:           ModelSelection{HarnessID: configuration.Claude, ModelID: "claude-opus-4-6", Variant: "medium"},
		To:             ModelSelection{HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex", Variant: "xhigh"},
		Compaction: &CompactionCheckpoint{
			ID:              "cp_1",
			ConversationID:  "dm_1",
			FromSequence:    1,
			ThroughSequence: 2,
			Summary:         "Implemented auth token store and unit tests.",
		},
		RecentMessages: []Message{
			{ID: "m1", ConversationID: "dm_1", Sequence: 1, AuthorKind: AuthorHuman, AuthorID: "human", Content: "old compacted msg"},
			{ID: "m3", ConversationID: "dm_1", Sequence: 3, AuthorKind: AuthorHuman, AuthorID: "human", Content: "Now add refresh token rotation"},
			{ID: "m4", ConversationID: "dm_1", Sequence: 4, AuthorKind: AuthorBot, AuthorID: "backend", Content: "Drafted rotation spec in auth/refresh.go"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{
		"claude/claude-opus-4-6 (medium)",
		"codex/gpt-5.3-codex (xhigh)",
		"Implemented auth token store",
		"Now add refresh token rotation",
		"Drafted rotation spec",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("expected handoff summary to contain %q, got:\n%s", want, summary)
		}
	}
	if strings.Contains(summary, "old compacted msg") {
		t.Fatalf("expected compacted message #1 to be excluded, got:\n%s", summary)
	}
}

func TestRenderConversationContext_IncludesHandoffPreface(t *testing.T) {
	dmConv := Conversation{
		ID:      "home_1",
		Mode:    ModeGlobalHome,
		DMBotID: "assistant",
	}
	rendered, err := RenderConversationContext(RenderHistoryRequest{
		Conversation:   dmConv,
		RecipientBotID: "assistant",
		HandoffPreface: "Switched from claude to antigravity/gemini-3-pro (high).",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(rendered.Text, "## Model Handoff Briefing") {
		t.Fatalf("expected handoff briefing section, got:\n%s", rendered.Text)
	}
	if !strings.Contains(rendered.Text, "Switched from claude to antigravity/gemini-3-pro (high).") {
		t.Fatalf("expected handoff preface text, got:\n%s", rendered.Text)
	}
}

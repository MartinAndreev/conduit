package chat_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

type steerableFakeExecutor struct {
	fakeExecutor
	evictMu     sync.Mutex
	evictedIDs  []string
}

func (f *steerableFakeExecutor) TrySteerBotTurn(_ context.Context, _ appchat.BotTurnRequest) (bool, error) {
	return false, nil
}

func (f *steerableFakeExecutor) EvictConversationSessions(conversationID string) {
	_ = lockscope.WithMutexLock(&f.evictMu, func() error {
		f.evictedIDs = append(f.evictedIDs, conversationID)
		return nil
	})
}

func (f *steerableFakeExecutor) EvictThreadSessions(_, _ string) {}
func (f *steerableFakeExecutor) EvictAllSessions()               {}

func (f *steerableFakeExecutor) evicted() []string {
	var out []string
	_ = lockscope.WithMutexLock(&f.evictMu, func() error {
		out = append([]string(nil), f.evictedIDs...)
		return nil
	})
	return out
}

func TestConversationModelSwitchAndHandoffLifecycle(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	steerable := &steerableFakeExecutor{}
	h.chatSvc.Executor = steerable
	h.chatSvc.DataDir = h.dataDir

	// Group chat rejects per-conversation model override.
	groupConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thr-1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	if _, err := h.chatSvc.SetConversationModel(ctx, appchat.SetConversationModelRequest{
		ConversationID: groupConv.ID,
		HarnessID:      configuration.Claude,
		ModelID:        "claude-opus-4-6",
		Variant:        "high",
	}); !errors.Is(err, domain.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest on group chat, got %v", err)
	}

	// Open Thread Private DM with @coder (default: codex/gpt-5).
	dmConv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thr-1", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}

	initialView, err := h.chatSvc.GetConversationModel(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("GetConversationModel: %v", err)
	}
	if !initialView.DirectChat || initialView.Overridden {
		t.Fatalf("unexpected initial view: %+v", initialView)
	}
	if initialView.Active.HarnessID != configuration.Codex || initialView.Active.ModelID != "gpt-5" {
		t.Fatalf("expected default codex/gpt-5, got %+v", initialView.Active)
	}

	// First turn runs on bot default.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		Content:        "Let's design the payment webhook retry queue.",
	}); err != nil {
		t.Fatalf("first SendMessage: %v", err)
	}

	// Switch model & harness to Claude Opus with xhigh effort.
	switched, err := h.chatSvc.SetConversationModel(ctx, appchat.SetConversationModelRequest{
		ConversationID: dmConv.ID,
		HarnessID:      configuration.Claude,
		ModelID:        "claude-opus-4-6",
		Variant:        "xhigh",
	})
	if err != nil {
		t.Fatalf("SetConversationModel: %v", err)
	}
	if !switched.Overridden || !switched.HandoffApplied {
		t.Fatalf("expected overridden=true handoff_applied=true, got %+v", switched)
	}
	if switched.Active.HarnessID != configuration.Claude || switched.Active.ModelID != "claude-opus-4-6" || switched.Active.Variant != "xhigh" {
		t.Fatalf("unexpected active selection: %+v", switched.Active)
	}

	// Warm session eviction must have happened.
	if ev := steerable.evicted(); len(ev) != 1 || ev[0] != dmConv.ID {
		t.Fatalf("expected 1 eviction for %s, got %v", dmConv.ID, ev)
	}

	// Bot global profile must remain untouched (still codex/gpt-5).
	botProfile, err := h.botsSvc.GetBot(ctx, "coder", appbots.ProjectRef{ProjectID: "proj-1"})
	if err != nil {
		t.Fatalf("GetBot: %v", err)
	}
	if botProfile.Mapping.Target.HarnessID != configuration.Codex || botProfile.Mapping.Target.ModelID != "gpt-5" {
		t.Fatalf("bot profile was mutated: %+v", botProfile.Mapping.Target)
	}

	// Transparent system message recorded in conversation.
	msgs, err := h.chatSvc.ListMessages(ctx, dmConv.ID, 0, 50)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	foundNotice := false
	for _, m := range msgs {
		if m.AuthorKind == domain.AuthorSystem && strings.Contains(m.Content, "Switched to claude/claude-opus-4-6 (xhigh) — context handed off") {
			foundNotice = true
			break
		}
	}
	if !foundNotice {
		t.Fatalf("expected transparent switch system message, got %+v", msgs)
	}

	// Next turn uses overridden target and receives the structured handoff briefing.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		Content:        "Continue with the exponential backoff formula.",
	}); err != nil {
		t.Fatalf("second SendMessage: %v", err)
	}

	turns := steerable.allTurns()
	if len(turns) != 2 {
		t.Fatalf("expected 2 bot turns, got %d", len(turns))
	}
	second := turns[1].Req
	if second.Bot.Mapping.Target.HarnessID != configuration.Claude ||
		second.Bot.Mapping.Target.ModelID != "claude-opus-4-6" ||
		second.Bot.Mapping.Target.Variant != "xhigh" {
		t.Fatalf("second turn did not use override: %+v", second.Bot.Mapping.Target)
	}
	if !second.ForceHistoryContext {
		t.Fatalf("expected ForceHistoryContext=true on handoff turn")
	}
	if !strings.Contains(second.HistoryContext, "## Model Handoff Briefing") ||
		!strings.Contains(second.HistoryContext, "payment webhook retry queue") {
		t.Fatalf("expected handoff briefing with prior context, got:\n%s", second.HistoryContext)
	}

	// Third turn keeps override, but one-shot handoff preface is already consumed.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		Content:        "Add dead-letter queue handling too.",
	}); err != nil {
		t.Fatalf("third SendMessage: %v", err)
	}
	turns = steerable.allTurns()
	third := turns[2].Req
	if third.Bot.Mapping.Target.HarnessID != configuration.Claude || third.ForceHistoryContext {
		t.Fatalf("third turn expected claude without ForceHistoryContext, got target=%+v force=%v", third.Bot.Mapping.Target, third.ForceHistoryContext)
	}
	if strings.Contains(third.HistoryContext, "## Model Handoff Briefing") {
		t.Fatalf("expected one-shot handoff briefing to be consumed after first post-switch turn")
	}

	// Persistence across daemon restart (new Service instance pointing at same DataDir).
	restarted := appchat.NewService(appchat.Service{
		Store:    h.store.Chat(),
		Blobs:    chatinfra.NewAttachmentStore(h.dataDir),
		Bots:     h.botsSvc,
		Executor: steerable,
		DataDir:  h.dataDir,
	})
	persistedView, err := restarted.GetConversationModel(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("restarted GetConversationModel: %v", err)
	}
	if !persistedView.Overridden || persistedView.Active.HarnessID != configuration.Claude || persistedView.Active.Variant != "xhigh" {
		t.Fatalf("override did not persist across restart: %+v", persistedView)
	}

	// Reset restores bot default and hands off cleanly.
	resetView, err := restarted.ResetConversationModel(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("ResetConversationModel: %v", err)
	}
	if resetView.Overridden || !resetView.HandoffApplied {
		t.Fatalf("expected overridden=false handoff_applied=true after reset, got %+v", resetView)
	}
	if resetView.Active.HarnessID != configuration.Codex || resetView.Active.ModelID != "gpt-5" {
		t.Fatalf("expected default codex/gpt-5 after reset, got %+v", resetView.Active)
	}
	if ev := steerable.evicted(); len(ev) != 2 {
		t.Fatalf("expected eviction on reset as well, got %v", ev)
	}
}

func TestSavedAntigravityOverrideIsRepairedOnLoad(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)
	h.chatSvc.Executor = &steerableFakeExecutor{}
	h.chatSvc.DataDir = h.dataDir
	conv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thr-1", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}
	saved := `{"overrides":{"` + conv.ID + `":{"conversation_id":"` + conv.ID + `","selection":{"harness_id":"antigravity","provider_id":"google","model_id":"gemini-neon","variant":"xhigh"}}}}`
	if err := os.WriteFile(filepath.Join(h.dataDir, "chat-model-overrides.json"), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := h.chatSvc.GetConversationModel(ctx, conv.ID)
	if err != nil {
		t.Fatalf("GetConversationModel: %v", err)
	}
	if !view.Overridden || view.Active.ProviderID != "" || view.Active.ModelID != "gemini-4-neon" || view.Active.Variant != "xhigh" {
		t.Fatalf("active = %+v", view.Active)
	}
}

package chat_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

type inspectingFakeExecutor struct {
	steerableFakeExecutor
	botEvictMu  sync.Mutex
	evictedBots []string
}

func (f *inspectingFakeExecutor) EvictConversationBotSession(conversationID, botID string) int {
	_ = lockscope.WithMutexLock(&f.botEvictMu, func() error {
		f.evictedBots = append(f.evictedBots, conversationID+":"+botID)
		return nil
	})
	return 1
}

func (f *inspectingFakeExecutor) HasConversationBotSession(_, _ string) bool {
	return true
}

func (f *inspectingFakeExecutor) botEvictions() []string {
	var out []string
	_ = lockscope.WithMutexLock(&f.botEvictMu, func() error {
		out = append([]string(nil), f.evictedBots...)
		return nil
	})
	return out
}

func TestGroupChatPerAgentContextAndTargetedCompact(t *testing.T) {
	ctx := context.Background()
	exec := &inspectingFakeExecutor{}
	exec.handler = func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		tokens := int64(50_000)
		if req.Bot.ID == "coder" {
			tokens = 180_000 // ~66% of 272k
		}
		return appchat.BotTurnResult{
			ReplyText: "Reply from " + req.Bot.Handle,
			Usage: domain.TurnTokenUsage{
				InputTokens:   tokens,
				OutputTokens:  1200,
				ContextTokens: tokens + 1200,
			},
		}, nil
	}

	h := newTestHarness(t, nil)
	h.chatSvc.Executor = exec

	groupConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thr-ctx")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	// Send turns to @coder and @architect in the same group chat.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		Content:        "@coder @architect review the database layer",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	view, err := h.chatSvc.GetConversationContext(ctx, groupConv.ID)
	if err != nil {
		t.Fatalf("GetConversationContext: %v", err)
	}
	if view.Mode != domain.ModeGroup || len(view.Bots) < 2 {
		t.Fatalf("expected group view with >=2 bots, got %+v", view)
	}
	// Hottest bot (@coder at 181.2k/272k = 66.6%) must sort first.
	if view.Bots[0].BotID != "coder" || view.Bots[0].Source != "provider_usage" || view.Bots[0].UsedTokens != 181_200 {
		t.Fatalf("unexpected hottest bot entry: %+v", view.Bots[0])
	}

	// Compact ONLY @coder via targeted CompactConversation.
	res, err := h.chatSvc.CompactConversation(ctx, appchat.CompactRequest{
		ConversationID: groupConv.ID,
		TargetBotID:    "coder",
		Explicit:       true,
		Announce:       true,
	})
	if err != nil {
		t.Fatalf("targeted CompactConversation: %v", err)
	}
	if res.TargetBotID != "coder" || res.BeforeTokens != 181_200 || res.AfterTokens >= res.BeforeTokens {
		t.Fatalf("unexpected targeted compact result: %+v", res)
	}

	// Only @coder's warm session should be evicted (not the whole conversation).
	if ev := exec.botEvictions(); len(ev) != 1 || ev[0] != groupConv.ID+":coder" {
		t.Fatalf("expected single per-bot eviction for coder, got %v", ev)
	}
	if convEv := exec.evicted(); len(convEv) != 0 {
		t.Fatalf("expected no full-conversation eviction on per-bot compact, got %v", convEv)
	}

	// Verify @coder's usage dropped while @architect's stayed untouched.
	afterView, err := h.chatSvc.GetConversationContext(ctx, groupConv.ID)
	if err != nil {
		t.Fatalf("GetConversationContext after compact: %v", err)
	}
	var coderAfter, archAfter domain.BotContextWindowView
	for _, b := range afterView.Bots {
		if b.BotID == "coder" {
			coderAfter = b
		}
		if b.BotID == "architect" {
			archAfter = b
		}
	}
	if coderAfter.UsedTokens >= 10_000 {
		t.Fatalf("expected @coder tokens to drop after compact, got %d", coderAfter.UsedTokens)
	}
	if archAfter.UsedTokens != 51_200 {
		t.Fatalf("expected @architect tokens to remain 51200, got %d", archAfter.UsedTokens)
	}

	// Next turn to @coder injects the one-shot compacted briefing.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		Content:        "@coder continue migration",
	}); err != nil {
		t.Fatalf("follow-up SendMessage: %v", err)
	}
	turns := exec.allTurns()
	last := turns[len(turns)-1].Req
	if !last.ForceHistoryContext || !strings.Contains(last.HistoryContext, "Context for @coder was compacted") {
		t.Fatalf("expected compacted briefing for @coder, got force=%v history=%s", last.ForceHistoryContext, last.HistoryContext)
	}
}

func TestAutoCompactionTriggersAtThreshold(t *testing.T) {
	ctx := context.Background()
	exec := &inspectingFakeExecutor{}
	exec.handler = func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		// Compaction summarizer prompt returns a crisp summary; normal turns report 90% usage.
		if strings.Contains(req.Prompt, "concise, factual compaction summary") {
			return appchat.BotTurnResult{ReplyText: "Compacted summary of payment pipeline."}, nil
		}
		// 245k / 272k = 90.1% (>= 85% auto-compact threshold).
		return appchat.BotTurnResult{
			ReplyText: "Detailed response from " + req.Bot.Handle,
			Usage: domain.TurnTokenUsage{
				InputTokens:   244_000,
				OutputTokens:  1_000,
				ContextTokens: 245_000,
			},
		}, nil
	}

	h := newTestHarness(t, nil)
	h.chatSvc.Executor = exec

	dmConv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thr-auto", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}

	// Send 3 turns so there is enough history to compact when threshold hits.
	for i := 0; i < 2; i++ {
		if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
			ConversationID: dmConv.ID,
			Content:        "Analyze module part",
		}); err != nil {
			t.Fatalf("SendMessage %d: %v", i, err)
		}
	}

	// Poll briefly for background auto-compaction goroutine to post its system notice.
	deadline := time.Now().Add(3 * time.Second)
	foundAuto := false
	for time.Now().Before(deadline) {
		msgs, err := h.chatSvc.ListMessages(ctx, dmConv.ID, 0, 50)
		if err == nil {
			for _, m := range msgs {
				if m.AuthorKind == domain.AuthorSystem && strings.Contains(m.Content, "Auto-compacted") {
					foundAuto = true
					break
				}
			}
		}
		if foundAuto {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !foundAuto {
		t.Fatalf("expected Auto-compacted system notice after crossing 85%% context threshold")
	}
}

type stubContextLimitPort struct {
	limit int64
}

func (s stubContextLimitPort) ResolveModelContextWindow(_ context.Context, _ configuration.HarnessID, _ string) int64 {
	return s.limit
}

func TestContextWindowUsesCatalogAndPersistsProviderUsage(t *testing.T) {
	ctx := context.Background()
	exec := &inspectingFakeExecutor{}
	exec.handler = func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		return appchat.BotTurnResult{
			ReplyText: "Reply",
			Usage: domain.TurnTokenUsage{
				InputTokens:         120_000,
				OutputTokens:        2_000,
				ContextTokens:       122_000,
				ContextWindowTokens: 1_000_000,
			},
		}, nil
	}

	h := newTestHarness(t, nil)
	h.chatSvc.Executor = exec
	h.chatSvc.DataDir = h.dataDir
	h.chatSvc.ContextLimits = stubContextLimitPort{limit: 500_000}

	dmConv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thr-persist", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}

	// Before first turn, catalog context limit (500k) is used.
	before, err := h.chatSvc.GetConversationContext(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("GetConversationContext before: %v", err)
	}
	if before.Bots[0].ContextLimitTokens != 500_000 {
		t.Fatalf("expected catalog limit 500000 before turn, got %d", before.Bots[0].ContextLimitTokens)
	}

	// After a turn reporting 122k / 1M, live provider context window wins and persists across restart.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		Content:        "Analyze architecture",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	restarted := appchat.NewService(appchat.Service{
		Store:         h.store.Chat(),
		Bots:          h.botsSvc,
		Executor:      exec,
		ContextLimits: stubContextLimitPort{limit: 500_000},
		DataDir:       h.dataDir,
	})
	after, err := restarted.GetConversationContext(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("restarted GetConversationContext: %v", err)
	}
	if after.Bots[0].UsedTokens != 122_000 || after.Bots[0].ContextLimitTokens != 1_000_000 || after.Bots[0].Source != "provider_usage" {
		t.Fatalf("expected persisted 122k/1M provider_usage, got %+v", after.Bots[0])
	}
}

func TestContextUsageReportPersistsBreakdownAndLearnedSmallerWindow(t *testing.T) {
	ctx := context.Background()
	exec := &inspectingFakeExecutor{}
	exec.handler = func(_ context.Context, _ appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		return appchat.BotTurnResult{
			ReplyText: "Reply",
			ContextReport: &provider.ContextUsageReport{
				Model:               "gpt-5",
				UsedTokens:          275_900,
				WindowTokens:        400_000,
				Percentage:          69,
				AutoCompactEnabled:  true,
				AutoCompactAtTokens: 367_000,
				Categories: []provider.ContextUsageCategory{
					{ID: "messages", Name: "Messages", Tokens: 248_800},
					{ID: "mcp_instructions", Name: "MCP instructions", Tokens: 1_600},
					{ID: "mcp_tools", Name: "MCP tools (deferred)", Tokens: 37_100, Deferred: true},
				},
			},
		}, nil
	}

	h := newTestHarness(t, nil)
	h.chatSvc.Executor = exec
	h.chatSvc.DataDir = h.dataDir
	// Catalog reports 1M, but Claude/provider actually runs with a 400k window.
	h.chatSvc.ContextLimits = stubContextLimitPort{limit: 1_000_000}

	dmConv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thr-report", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		Content:        "Inspect MCP context",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	restarted := appchat.NewService(appchat.Service{
		Store:         h.store.Chat(),
		Bots:          h.botsSvc,
		Executor:      exec,
		ContextLimits: stubContextLimitPort{limit: 1_000_000},
		DataDir:       h.dataDir,
	})
	view, err := restarted.GetConversationContext(ctx, dmConv.ID)
	if err != nil {
		t.Fatalf("GetConversationContext: %v", err)
	}
	b := view.Bots[0]
	if b.ContextLimitTokens != 400_000 || b.UsedTokens != 275_900 || b.BreakdownSource != "provider_report" || len(b.Breakdown) != 3 {
		t.Fatalf("expected persisted 275.9k/400k provider_report breakdown, got %+v", b)
	}

	// A brand-new conversation using the same model inherits the learned 400k effective window!
	freshDM, err := restarted.OpenThreadDM(ctx, "proj-1", "thr-fresh-400k", "coder")
	if err != nil {
		t.Fatalf("OpenThreadDM fresh: %v", err)
	}
	freshView, err := restarted.GetConversationContext(ctx, freshDM.ID)
	if err != nil {
		t.Fatalf("GetConversationContext fresh: %v", err)
	}
	if freshView.Bots[0].ContextLimitTokens != 400_000 {
		t.Fatalf("expected fresh conversation to inherit learned 400k window, got %d", freshView.Bots[0].ContextLimitTokens)
	}
}

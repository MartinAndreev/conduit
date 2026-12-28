package chat_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	domain "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type recordedTurn struct {
	Req appchat.BotTurnRequest
}

type fakeExecutor struct {
	mu      sync.Mutex
	turns   []recordedTurn
	handler func(ctx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error)
}

func (f *fakeExecutor) RunBotTurn(ctx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		f.turns = append(f.turns, recordedTurn{Req: req})
		return nil
	})
	if f.handler != nil {
		return f.handler(ctx, req)
	}
	return appchat.BotTurnResult{
		ReplyText: "Ack from " + req.Bot.Handle,
		SessionID: "sess-1",
		RunID:     "run-1",
	}, nil
}

func (f *fakeExecutor) allTurns() []recordedTurn {
	var out []recordedTurn
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		out = append([]recordedTurn(nil), f.turns...)
		return nil
	})
	return out
}

type testHarness struct {
	t        *testing.T
	store    *turso.Store
	botsSvc  appbots.Service
	chatSvc  *appchat.Service
	exec     *fakeExecutor
	mu       sync.Mutex
	events   []string
	dataDir  string
}

func newTestHarness(t *testing.T, handler func(ctx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error)) *testHarness {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	localBots := botsinfra.NewLocalStore(dataDir)
	// Configure local mappings: architect -> antigravity (image-capable), coder/reviewer/tester -> codex (text-only).
	if err := localBots.WriteLocalMappings(ctx, bots.LocalMappingConfig{
		SchemaVersion: bots.CurrentMappingSchemaVersion,
		Tiers: map[bots.ModelTier]bots.LocalMappingEntry{
			bots.TierFast:      {HarnessID: configuration.Codex, ModelID: "gpt-5-mini"},
			bots.TierBalanced:  {HarnessID: configuration.Codex, ModelID: "gpt-5"},
			bots.TierReasoning: {HarnessID: configuration.Antigravity, ModelID: "gemini-pro"},
		},
		Bots: map[bots.BotID]bots.LocalMappingEntry{
			"architect": {HarnessID: configuration.Antigravity, ModelID: "gemini-pro"},
			"coder":     {HarnessID: configuration.Codex, ModelID: "gpt-5"},
			"reviewer":  {HarnessID: configuration.Codex, ModelID: "gpt-5"},
			"tester":    {HarnessID: configuration.Codex, ModelID: "gpt-5-mini"},
		},
	}); err != nil {
		t.Fatalf("write local mappings: %v", err)
	}

	botsSvc := appbots.Service{
		Local:   localBots,
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
	}

	h := &testHarness{
		t:       t,
		store:   store,
		botsSvc: botsSvc,
		exec:    &fakeExecutor{handler: handler},
		dataDir: dataDir,
	}

	h.chatSvc = appchat.NewService(appchat.Service{
		Store:    store.Chat(),
		Blobs:    chatinfra.NewAttachmentStore(dataDir),
		Bots:     botsSvc,
		Executor: h.exec,
		PublishLive: func(kind string, _ any) {
			_ = lockscope.WithMutexLock(&h.mu, func() error {
				h.events = append(h.events, kind)
				return nil
			})
		},
	})
	return h
}

func (h *testHarness) liveEvents() []string {
	var out []string
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		out = append([]string(nil), h.events...)
		return nil
	})
	return out
}

func TestGroupChatAddressing_DefaultAllGroupAndExplicitOnly(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		ActiveBots:        []bots.BotID{"architect", "coder"},
		ReplaceActiveBots: true,
	}); err != nil {
		t.Fatalf("UpdateThreadSettings: %v", err)
	}

	// 1. No @tag defaults to @all (architect + coder).
	res, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "Let's discuss caching",
	})
	if err != nil {
		t.Fatalf("SendMessage default @all: %v", err)
	}
	if !slices.Equal(res.RoutingDecision.Targets, []bots.BotID{"architect", "coder"}) {
		t.Fatalf("targets = %v, want [architect coder]", res.RoutingDecision.Targets)
	}
	if len(res.BotMessages) != 2 {
		t.Fatalf("len(BotMessages) = %d, want 2", len(res.BotMessages))
	}

	// 2. @group (@dev-squad -> architect, coder, tester).
	resGroup, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@dev-squad please review the API",
	})
	if err != nil {
		t.Fatalf("SendMessage @dev-squad: %v", err)
	}
	if !slices.Equal(resGroup.RoutingDecision.Targets, []bots.BotID{"architect", "coder", "tester"}) {
		t.Fatalf("group targets = %v, want [architect coder tester]", resGroup.RoutingDecision.Targets)
	}

	// 3. Configure explicit_only: untagged message records without waking bots.
	mode := domain.DefaultAddressExplicit
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		DefaultAddressing: &mode,
	}); err != nil {
		t.Fatalf("UpdateThreadSettings explicit_only: %v", err)
	}
	resNoTag, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "quiet note",
	})
	if err != nil {
		t.Fatalf("SendMessage explicit_only: %v", err)
	}
	if len(resNoTag.BotMessages) != 0 {
		t.Fatalf("expected 0 bot messages under explicit_only, got %d", len(resNoTag.BotMessages))
	}
}

func TestPrivateDM_StrictIsolationFromGroupChatAndOtherBots(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	groupConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-1")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	dmConv, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thread-1", "architect")
	if err != nil {
		t.Fatalf("OpenThreadDM: %v", err)
	}

	// Even if user writes @all @coder inside @architect's Private DM, only @architect wakes.
	dmRes, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: dmConv.ID,
		AuthorID:       "martin",
		Content:        "@all @coder TOP_SECRET_DM_PAYLOAD_999",
	})
	if err != nil {
		t.Fatalf("SendMessage DM: %v", err)
	}
	if !slices.Equal(dmRes.RoutingDecision.Targets, []bots.BotID{"architect"}) {
		t.Fatalf("DM targets = %v, want [architect]", dmRes.RoutingDecision.Targets)
	}

	// Now send a group chat message to @coder and verify @coder never sees DM content.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		AuthorID:       "martin",
		Content:        "@coder what do you see in history?",
	}); err != nil {
		t.Fatalf("SendMessage group: %v", err)
	}

	for _, turn := range h.exec.allTurns() {
		if turn.Req.Bot.ID == "coder" {
			if strings.Contains(turn.Req.HistoryContext, "TOP_SECRET_DM_PAYLOAD_999") {
				t.Fatalf("DM isolation violated! @coder received DM content in history: %s", turn.Req.HistoryContext)
			}
			if turn.Req.Conversation.ID != groupConv.ID {
				t.Fatalf("@coder ran in unexpected conversation %q", turn.Req.Conversation.ID)
			}
		}
	}

	// Verify ThreadSnapshot does not leak DM message body into group messages.
	snap, err := h.chatSvc.GetThreadSnapshot(ctx, "proj-1", "thread-1", 50)
	if err != nil {
		t.Fatalf("GetThreadSnapshot: %v", err)
	}
	for _, m := range snap.Messages {
		if strings.Contains(m.Content, "TOP_SECRET_DM_PAYLOAD_999") {
			t.Fatalf("ThreadSnapshot leaked DM message into group messages")
		}
	}
	if len(snap.PrivateDMs) != 1 || snap.PrivateDMs[0].DMBotID != "architect" {
		t.Fatalf("expected 1 private DM metadata entry for architect, got %+v", snap.PrivateDMs)
	}
}

func TestGlobalBotHomeChat_OutsideProjectContext(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	// Seed a project group chat to ensure zero leakage into Global Home Chat.
	groupConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-secret", "thread-secret")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: groupConv.ID,
		AuthorID:       "martin",
		Content:        "@reviewer PROJECT_SECRET_CONTEXT_123",
	}); err != nil {
		t.Fatalf("SendMessage group: %v", err)
	}

	homeConv, err := h.chatSvc.OpenGlobalHomeChat(ctx, "reviewer")
	if err != nil {
		t.Fatalf("OpenGlobalHomeChat: %v", err)
	}
	if homeConv.Mode != domain.ModeGlobalHome || homeConv.ProjectID != "" || homeConv.ThreadID != "" {
		t.Fatalf("unexpected Global Home conversation: %+v", homeConv)
	}

	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: homeConv.ID,
		AuthorID:       "martin",
		Content:        "Please refine your SOUL.md to prioritize security checks",
	}); err != nil {
		t.Fatalf("SendMessage global home: %v", err)
	}

	turns := h.exec.allTurns()
	last := turns[len(turns)-1].Req
	if last.ScopeKind != domainmcp.ScopeGlobalHome {
		t.Fatalf("Global Home turn ScopeKind = %q, want %q", last.ScopeKind, domainmcp.ScopeGlobalHome)
	}
	if last.Conversation.ProjectID != "" {
		t.Fatalf("Global Home turn carried project_id %q", last.Conversation.ProjectID)
	}
	if strings.Contains(last.HistoryContext, "PROJECT_SECRET_CONTEXT_123") {
		t.Fatalf("Global Home Chat leaked project context: %s", last.HistoryContext)
	}
}

func TestLoopGuard_AutoPausesOnBotHopLimit_MentionsAndAskBot(t *testing.T) {
	ctx := context.Background()
	// Ping-pong bots: architect mentions @coder, coder mentions @architect forever.
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		if req.Bot.ID == "architect" {
			return appchat.BotTurnResult{ReplyText: "@coder please double-check this"}, nil
		}
		return appchat.BotTurnResult{ReplyText: "@architect please confirm design"}, nil
	})

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-loop")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	maxHops := 3
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{
		ProjectID:  "proj-1",
		ThreadID:   "thread-loop",
		MaxBotHops: &maxHops,
	}); err != nil {
		t.Fatalf("UpdateThreadSettings: %v", err)
	}

	res, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@architect start discussion",
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if !res.ThreadAutoPause {
		t.Fatalf("expected ThreadAutoPause=true after hitting max_bot_hops=%d", maxHops)
	}
	// Initial human->architect reply + 3 allowed hops = 4 bot replies total, then paused on 4th hop attempt.
	if len(res.BotMessages) != 4 {
		t.Fatalf("len(BotMessages) = %d, want 4 (1 initial + 3 hops)", len(res.BotMessages))
	}

	settings, err := h.chatSvc.GetThreadSettings(ctx, "proj-1", "thread-loop")
	if err != nil {
		t.Fatalf("GetThreadSettings: %v", err)
	}
	if !settings.Paused || settings.ConsecutiveBotHops != 3 {
		t.Fatalf("expected Paused=true and ConsecutiveBotHops=3, got Paused=%v Hops=%d", settings.Paused, settings.ConsecutiveBotHops)
	}
	if !slices.Contains(h.liveEvents(), appchat.EventChatThreadPaused) {
		t.Fatalf("expected %s live event, got %v", appchat.EventChatThreadPaused, h.liveEvents())
	}

	// While paused, further messages fail with ErrPaused until /resume.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder try while paused",
	}); !errors.Is(err, domain.ErrPaused) {
		t.Fatalf("expected ErrPaused while paused, got %v", err)
	}

	// /resume unpauses and resets consecutive hop counter.
	resumeRes, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "/resume",
	})
	if err != nil || resumeRes.SystemMessage == nil {
		t.Fatalf("/resume failed: %v", err)
	}
	settings, _ = h.chatSvc.GetThreadSettings(ctx, "proj-1", "thread-loop")
	if settings.Paused || settings.ConsecutiveBotHops != 0 {
		t.Fatalf("after /resume: Paused=%v Hops=%d, want false/0", settings.Paused, settings.ConsecutiveBotHops)
	}

	// Test conduit_ask_bot MCP path hitting hop limit -> auto-pause.
	h.exec.handler = func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		return appchat.BotTurnResult{ReplyText: "Answer from " + req.Bot.Handle}, nil
	}
	for i := 1; i <= 3; i++ {
		askRes, aerr := h.chatSvc.AskBot(ctx, mcptools.AskBotRequest{
			ProjectID: "proj-1",
			ThreadID:  "thread-loop",
			FromBotID: "coder",
			TargetBot: "reviewer",
			Question:  "Does this look safe?",
		})
		if aerr != nil || askRes.Status != "replied" {
			t.Fatalf("AskBot hop %d = (%+v, %v), want replied", i, askRes, aerr)
		}
	}
	// 4th AskBot exceeds maxHops=3 and auto-pauses.
	askPaused, aerr := h.chatSvc.AskBot(ctx, mcptools.AskBotRequest{
		ProjectID: "proj-1",
		ThreadID:  "thread-loop",
		FromBotID: "coder",
		TargetBot: "reviewer",
		Question:  "One more question?",
	})
	if aerr != nil {
		t.Fatalf("AskBot auto-pause returned unexpected error: %v", aerr)
	}
	if askPaused.Status != "paused_hop_limit" {
		t.Fatalf("AskBot status = %q, want paused_hop_limit", askPaused.Status)
	}
	settings, _ = h.chatSvc.GetThreadSettings(ctx, "proj-1", "thread-loop")
	if !settings.Paused {
		t.Fatalf("expected thread to be auto-paused after AskBot exceeded hop limit")
	}
}

func TestConcurrencyLimitAndStopCancelsActiveTurns(t *testing.T) {
	ctx := context.Background()
	var current atomic.Int32
	var peak atomic.Int32

	h := newTestHarness(t, func(turnCtx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		c := current.Add(1)
		for {
			prev := peak.Load()
			if c <= prev || peak.CompareAndSwap(prev, c) {
				break
			}
		}
		defer current.Add(-1)
		select {
		case <-time.After(40 * time.Millisecond):
			return appchat.BotTurnResult{ReplyText: "done " + req.Bot.Handle}, nil
		case <-turnCtx.Done():
			return appchat.BotTurnResult{}, turnCtx.Err()
		}
	})

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-conc")
	if err != nil {
		t.Fatal(err)
	}
	maxConc := 2
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-conc",
		ActiveBots:        []bots.BotID{"architect", "coder", "reviewer", "tester"},
		ReplaceActiveBots: true,
		MaxConcurrentBots: &maxConc,
	}); err != nil {
		t.Fatal(err)
	}

	res, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@all run parallel checks",
	})
	if err != nil {
		t.Fatalf("SendMessage @all: %v", err)
	}
	if len(res.BotMessages) != 4 {
		t.Fatalf("expected all 4 bots to finish, got %d", len(res.BotMessages))
	}
	if peak.Load() > 2 {
		t.Fatalf("peak concurrent bots = %d, exceeded MaxConcurrentBots=2", peak.Load())
	}

	// Now test immediate cancellation via PauseThread(..., cancelActive=true).
	started := make(chan struct{})
	h.exec.handler = func(turnCtx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		close(started)
		<-turnCtx.Done()
		return appchat.BotTurnResult{}, turnCtx.Err()
	}

	errCh := make(chan error, 1)
	go func() {
		_, sendErr := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
			ConversationID: conv.ID,
			AuthorID:       "martin",
			Content:        "@coder start long work",
		})
		errCh <- sendErr
	}()

	<-started
	_, canceled, err := h.chatSvc.PauseThread(ctx, "proj-1", "thread-conc", "user pressed stop", true)
	if err != nil {
		t.Fatalf("PauseThread stop: %v", err)
	}
	if canceled != 1 {
		t.Fatalf("canceled = %d, want 1", canceled)
	}
	sendErr := <-errCh
	if !errors.Is(sendErr, context.Canceled) {
		t.Fatalf("expected running turn to fail with context.Canceled, got %v", sendErr)
	}
}

type stubTextOnlyCoderInspector struct{}

func (stubTextOnlyCoderInspector) InspectBotCapabilities(_ context.Context, profile bots.EffectiveBotProfile) appchat.HarnessCapabilityInfo {
	if profile.ID == "coder" {
		return appchat.HarnessCapabilityInfo{
			HarnessID:            "text-only-stub",
			ImageSupport:         provider.SupportUnsupported,
			ArtifactRefSupported: false,
		}
	}
	return appchat.HarnessCapabilityInfo{
		HarnessID:            "multimodal-stub",
		ImageSupport:         provider.SupportSupported,
		ArtifactRefSupported: true,
	}
}

func TestAttachments_SizeCapabilityAndTypedInputParts(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-att")
	if err != nil {
		t.Fatal(err)
	}

	// 0. Real registry: sending an image attachment to @coder (mapped to codex) now succeeds with InputArtifactRef.
	liveImgAtt, err := h.chatSvc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: conv.ID,
		FileName:       "codex-shot.png",
		MediaType:      "image/png",
		Data:           []byte("\x89PNG\r\n\x1a\ncodex-png-bytes"),
	})
	if err != nil {
		t.Fatalf("UploadAttachment codex png: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder check screenshot via real codex capability",
		AttachmentIDs:  []string{liveImgAtt.ID},
	}); err != nil {
		t.Fatalf("expected real codex harness to accept image attachment, got %v", err)
	}

	// Switch to deterministic stub inspector to verify both unsupported-image rejection and inline-text fallback.
	h.chatSvc.Capabilities = stubTextOnlyCoderInspector{}

	// 1. Oversized file rejected at upload.
	if _, err := h.chatSvc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: conv.ID,
		FileName:       "huge.txt",
		MediaType:      "text/plain",
		Data:           make([]byte, domain.DefaultMaxFileBytes+1),
	}); !errors.Is(err, domain.ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge, got %v", err)
	}

	// 2. Upload image attachment.
	imgAtt, err := h.chatSvc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: conv.ID,
		FileName:       "screenshot.png",
		MediaType:      "image/png",
		Data:           []byte("\x89PNG\r\n\x1a\nfake-png-bytes"),
	})
	if err != nil {
		t.Fatalf("UploadAttachment png: %v", err)
	}

	// 3. Sending image to @coder (mapped to codex -> unsupported image) fails with clear feedback.
	_, err = h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder inspect this UI bug",
		AttachmentIDs:  []string{imgAtt.ID},
	})
	if !errors.Is(err, domain.ErrUnsupportedImage) || !strings.Contains(err.Error(), "screenshot.png") {
		t.Fatalf("expected ErrUnsupportedImage mentioning screenshot.png, got %v", err)
	}

	// 4. Sending image to @architect (mapped to antigravity -> image supported) succeeds with InputArtifactRef.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@architect inspect this screenshot",
		AttachmentIDs:  []string{imgAtt.ID},
	}); err != nil {
		t.Fatalf("SendMessage image to antigravity bot failed: %v", err)
	}
	turns := h.exec.allTurns()
	lastParts := turns[len(turns)-1].Req.Parts
	foundArtifact := false
	for _, p := range lastParts {
		if p.Kind == provider.InputArtifactRef && p.MediaType == "image/png" && p.URI == imgAtt.StorageURI {
			foundArtifact = true
		}
	}
	if !foundArtifact {
		t.Fatalf("expected InputArtifactRef with image/png URI, got parts: %+v", lastParts)
	}

	// 5. Small text attachment sent to @coder (codex) uses inline text InputInstruction fallback
	// (never InputContext, which is reserved for spec-012 Project Memory).
	txtAtt, err := h.chatSvc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: conv.ID,
		FileName:       "trace.log",
		MediaType:      "text/plain",
		Data:           []byte("panic: nil pointer dereference"),
	})
	if err != nil {
		t.Fatalf("UploadAttachment txt: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder check log",
		AttachmentIDs:  []string{txtAtt.ID},
	}); err != nil {
		t.Fatalf("SendMessage text to codex failed: %v", err)
	}
	turns = h.exec.allTurns()
	lastParts = turns[len(turns)-1].Req.Parts
	foundInline := false
	for _, p := range lastParts {
		if p.Kind == provider.InputContext {
			t.Fatalf("inline attachment must NOT emit provider.InputContext (reserved for Project Memory)")
		}
		if p.Kind == provider.InputInstruction && strings.Contains(p.Text, "panic: nil pointer dereference") {
			foundInline = true
		}
	}
	if !foundInline {
		t.Fatalf("expected inline InputInstruction for small text file on codex, got %+v", lastParts)
	}

	// 6. Reusing an already-bound attachment ID fails cleanly.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder reuse attachment",
		AttachmentIDs:  []string{txtAtt.ID},
	}); !errors.Is(err, domain.ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest when reusing already-bound attachment, got %v", err)
	}

	// 7. Non-inlinable binary file on text-only harness (codex) is rejected upfront with ErrUnsupportedFile.
	pdfAtt, err := h.chatSvc.UploadAttachment(ctx, appchat.UploadAttachmentRequest{
		ConversationID: conv.ID,
		FileName:       "spec.pdf",
		MediaType:      "application/pdf",
		Data:           []byte("%PDF-1.7 binary"),
	})
	if err != nil {
		t.Fatalf("UploadAttachment pdf: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder read pdf",
		AttachmentIDs:  []string{pdfAtt.ID},
	}); !errors.Is(err, domain.ErrUnsupportedFile) {
		t.Fatalf("expected ErrUnsupportedFile for binary PDF on codex, got %v", err)
	}
}

func TestSlashCommandsAndCompactCheckpoint(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-slash")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Autocomplete palette includes built-ins, SKILL.md skills, and MCP shortcuts.
	palette, err := h.chatSvc.ListSlashCommands(ctx, appchat.SlashPaletteRequest{
		Mode:      domain.ModeGroup,
		ProjectID: "proj-1",
	})
	if err != nil {
		t.Fatalf("ListSlashCommands: %v", err)
	}
	var cmds []string
	for _, it := range palette {
		cmds = append(cmds, it.Command)
	}
	for _, want := range []string{"/architect-researcher", "/compact", "/grill-me", "/plan", "/schedule", "/browser", "/pr-review"} {
		if !slices.Contains(cmds, want) {
			t.Fatalf("slash palette %v missing %q", cmds, want)
		}
	}

	// 2. Skill slash command activates SKILL.md on the dispatched bot turn.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "/architect-researcher @architect design auth flow",
	}); err != nil {
		t.Fatalf("SendMessage /architect-researcher: %v", err)
	}
	turns := h.exec.allTurns()
	if !slices.Contains(turns[len(turns)-1].Req.ActiveSkills, "architect-researcher") {
		t.Fatalf("ActiveSkills = %v, want architect-researcher", turns[len(turns)-1].Req.ActiveSkills)
	}

	// 3. Seed several messages, run /compact, verify checkpoint created AND full history retained.
	for i := 0; i < 3; i++ {
		if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
			ConversationID: conv.ID,
			AuthorID:       "martin",
			Content:        "@coder step message",
		}); err != nil {
			t.Fatalf("seed msg %d: %v", i, err)
		}
	}

	beforeMsgs, err := h.chatSvc.ListMessages(ctx, conv.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeMsgs) < 6 {
		t.Fatalf("expected >= 6 messages before compaction, got %d", len(beforeMsgs))
	}

	compRes, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "/compact",
	})
	if err != nil {
		t.Fatalf("SendMessage /compact: %v", err)
	}
	if compRes.Compaction == nil || compRes.Compaction.Checkpoint == nil {
		t.Fatalf("expected durable compaction checkpoint, got %+v", compRes.Compaction)
	}

	// Full history stays intact in Turso (plus the system notice).
	afterMsgs, err := h.chatSvc.ListMessages(ctx, conv.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterMsgs) != len(beforeMsgs)+1 {
		t.Fatalf("messages after /compact = %d, want %d (full history preserved + system notice)", len(afterMsgs), len(beforeMsgs)+1)
	}

	// Subsequent turn receives compacted summary instead of compacted old messages.
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@coder continue after compact",
	}); err != nil {
		t.Fatalf("SendMessage after compact: %v", err)
	}
	turns = h.exec.allTurns()
	lastHistory := turns[len(turns)-1].Req.HistoryContext
	if !strings.Contains(lastHistory, "## Compacted Summary") {
		t.Fatalf("expected compacted summary in bot history context, got:\n%s", lastHistory)
	}
}

func TestListMessagesPageReverseCursorPagination(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-page")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
			ConversationID: conv.ID,
			AuthorID:       "martin",
			Content:        fmt.Sprintf("msg-%d", i),
		}); err != nil {
			t.Fatalf("SendMessage %d: %v", i, err)
		}
	}

	allMsgs, err := h.chatSvc.ListMessages(ctx, conv.ID, 0, 200)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(allMsgs) < 7 {
		t.Fatalf("expected >= 7 messages for multi-page test, got %d", len(allMsgs))
	}

	// Walk backwards pageSize=3 until hasMore == false and verify exact reconstruction.
	var pages [][]domain.Message
	var beforeSeq int64
	for guard := 0; guard < 30; guard++ {
		page, hasMore, err := h.chatSvc.ListMessagesPage(ctx, conv.ID, beforeSeq, 3)
		if err != nil {
			t.Fatalf("ListMessagesPage(before=%d): %v", beforeSeq, err)
		}
		if len(page) == 0 {
			t.Fatalf("unexpected empty page before=%d", beforeSeq)
		}
		pages = append(pages, page)
		if !hasMore {
			break
		}
		beforeSeq = page[0].Sequence
	}

	if len(pages) < 3 {
		t.Fatalf("expected >= 3 pages, got %d", len(pages))
	}
	var rebuilt []domain.Message
	for i := len(pages) - 1; i >= 0; i-- {
		rebuilt = append(rebuilt, pages[i]...)
	}
	if len(rebuilt) != len(allMsgs) {
		t.Fatalf("rebuilt %d messages != %d total", len(rebuilt), len(allMsgs))
	}
	for i := range allMsgs {
		if rebuilt[i].ID != allMsgs[i].ID || rebuilt[i].Sequence != allMsgs[i].Sequence {
			t.Fatalf("mismatch at idx %d: got (%s, seq=%d) want (%s, seq=%d)",
				i, rebuilt[i].ID, rebuilt[i].Sequence, allMsgs[i].ID, allMsgs[i].Sequence)
		}
	}
}

type failingWorktreeAllocator struct {
	failBotID string
}

func (f failingWorktreeAllocator) AllocateForBotTurn(_ context.Context, _, _, botID string, _ domainmcp.Role, _ bool, _ int, _ string) (appchat.WorktreeTurnLease, bool, error) {
	if botID == f.failBotID {
		return appchat.WorktreeTurnLease{}, false, errors.New("worktree allocation failed")
	}
	return appchat.WorktreeTurnLease{}, false, nil
}

func TestAsyncSendEmitsFailureOnEarlyWorktreeErrorAndContinuesSiblingHops(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		if req.Bot.ID == bots.BotID("architect") {
			return appchat.BotTurnResult{ReplyText: "Architecture checked — @reviewer please verify"}, nil
		}
		return appchat.BotTurnResult{ReplyText: "Reviewer verified"}, nil
	})

	var mu sync.Mutex
	var completedEvents []map[string]any
	h.chatSvc.PublishLive = func(kind string, payload any) {
		if kind == appchat.EventChatBotTurnComplete {
			if m, ok := payload.(map[string]any); ok {
				mu.Lock()
				completedEvents = append(completedEvents, m)
				mu.Unlock()
			}
		}
	}
	// Make @coder fail early during worktree allocation, while @architect succeeds and mentions @reviewer.
	h.chatSvc.Worktrees = failingWorktreeAllocator{failBotID: "coder"}

	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thr-async-partial")
	if err != nil {
		t.Fatalf("OpenGroupChat: %v", err)
	}

	res, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "@architect @coder check this together",
		Async:          true,
	})
	if err != nil {
		t.Fatalf("async SendMessage failed: %v", err)
	}
	if res.UserMessage == nil {
		t.Fatal("expected user message returned synchronously")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(completedEvents)
		mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	var sawCoderFailed, sawArchitectDone, sawReviewerHop bool
	for _, ev := range completedEvents {
		botID, _ := ev["bot_id"].(bots.BotID)
		status, _ := ev["status"].(string)
		switch {
		case botID == "coder" && status == "failed":
			sawCoderFailed = true
		case botID == "architect" && status == "completed":
			sawArchitectDone = true
		case botID == "reviewer" && status == "completed":
			sawReviewerHop = true
		}
	}
	if !sawCoderFailed {
		t.Fatalf("expected chat.bot_turn_completed(failed) for early worktree error on @coder, got %+v", completedEvents)
	}
	if !sawArchitectDone || !sawReviewerHop {
		t.Fatalf("expected @architect completion and @reviewer mention hop despite @coder failure, got %+v", completedEvents)
	}
}

type recordingWorktreeAllocator struct {
	mu              sync.Mutex
	allocatedThread string
}

func (r *recordingWorktreeAllocator) AllocateForBotTurn(_ context.Context, _, threadID, _ string, _ domainmcp.Role, _ bool, _ int, _ string) (appchat.WorktreeTurnLease, bool, error) {
	r.mu.Lock()
	r.allocatedThread = threadID
	r.mu.Unlock()
	return appchat.WorktreeTurnLease{WorktreeID: "wt-parent", WorkspaceDir: "/tmp/wt-parent"}, true, nil
}

func TestSubChatSharesParentWorktreeWithIsolatedMembers(t *testing.T) {
	ctx := context.Background()
	var repliedBots []bots.BotID
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		repliedBots = append(repliedBots, req.Bot.ID)
		return appchat.BotTurnResult{ReplyText: "Sub-chat reply from " + string(req.Bot.ID)}, nil
	})
	rec := &recordingWorktreeAllocator{}
	h.chatSvc.Worktrees = rec

	subThreadID := "thr-parent__sub__tab1"
	addrAll := domain.DefaultAddressAll
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{
		ProjectID:         "proj-1",
		ThreadID:          subThreadID,
		ActiveBots:        []bots.BotID{"architect", "reviewer"},
		ReplaceActiveBots: true,
		DefaultAddressing: &addrAll,
	}); err != nil {
		t.Fatalf("UpdateThreadSettings: %v", err)
	}

	subConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", subThreadID)
	if err != nil {
		t.Fatalf("OpenGroupChat(sub): %v", err)
	}
	parentConv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thr-parent")
	if err != nil {
		t.Fatalf("OpenGroupChat(parent): %v", err)
	}
	if subConv.ID == parentConv.ID {
		t.Fatalf("expected isolated sub-chat conversation ID, got same %s", subConv.ID)
	}

	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: subConv.ID,
		AuthorID:       "martin",
		Content:        "Review this design together",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	if rec.allocatedThread != "thr-parent" {
		t.Fatalf("expected worktree allocated for parent thread thr-parent, got %q", rec.allocatedThread)
	}
	if len(repliedBots) != 2 {
		t.Fatalf("expected only the 2 sub-chat bots to reply, got %v", repliedBots)
	}
}

func TestStopConversationCancelsActiveBotTurnAndEmitsCanceledStatus(t *testing.T) {
	ctx := context.Background()
	started := make(chan struct{}, 1)
	h := newTestHarness(t, func(turnCtx context.Context, _ appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-turnCtx.Done()
		return appchat.BotTurnResult{}, turnCtx.Err()
	})

	var mu sync.Mutex
	var lastStatus string
	h.chatSvc.PublishLive = func(kind string, payload any) {
		if kind == appchat.EventChatBotTurnComplete {
			if m, ok := payload.(map[string]any); ok {
				mu.Lock()
				lastStatus, _ = m["status"].(string)
				mu.Unlock()
			}
		}
	}

	conv, err := h.chatSvc.OpenGlobalHomeChat(ctx, "coder")
	if err != nil {
		t.Fatalf("OpenGlobalHomeChat: %v", err)
	}
	if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{
		ConversationID: conv.ID,
		AuthorID:       "martin",
		Content:        "Long running task",
		Async:          true,
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("bot turn never started")
	}

	canceled, err := h.chatSvc.StopConversation(ctx, conv.ID)
	if err != nil {
		t.Fatalf("StopConversation: %v", err)
	}
	if canceled != 1 {
		t.Fatalf("expected 1 canceled turn, got %d", canceled)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		st := lastStatus
		mu.Unlock()
		if st == "canceled" {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("expected chat.bot_turn_completed status='canceled', got %q", lastStatus)
}

func TestRefusedPermissionsAreExplainedInTheChat(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, func(_ context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
		return appchat.BotTurnResult{ReplyText: "done", DeniedPermissions: []appexec.DeniedPermission{
			{Summary: "Run command: make deploy", Reason: "the turn was started automatically"},
		}}, nil
	})
	conv, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", "thread-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, origin := range []appchat.MessageOrigin{appchat.OriginHuman, appchat.OriginAssistant, appchat.OriginSchedule, appchat.OriginAutomation, appchat.OriginWatcher} {
		if _, err := h.chatSvc.SendMessage(ctx, appchat.SendMessageRequest{ConversationID: conv.ID, Origin: origin, Content: "@coder deploy"}); err != nil {
			t.Fatalf("SendMessage(%s): %v", origin, err)
		}
	}
	var unattended []bool
	for _, turn := range h.exec.allTurns() {
		unattended = append(unattended, turn.Req.Unattended)
	}
	if !slices.Equal(unattended, []bool{false, false, true, true, true}) {
		t.Fatalf("unattended = %v", unattended)
	}
	snap, err := h.chatSvc.GetThreadSnapshot(ctx, "proj-1", "thread-1", 50)
	if err != nil {
		t.Fatal(err)
	}
	want := "Conduit refused @coder without asking you:\n- Run command: make deploy (the turn was started automatically)"
	if !slices.ContainsFunc(snap.Messages, func(m domain.Message) bool { return m.Content == want }) {
		t.Fatalf("no notice in %+v", snap.Messages)
	}
}

func TestApprovalNoticeStaysInItsPrivateChat(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)
	dm, err := h.chatSvc.OpenThreadDM(ctx, "proj-1", "thread-1", "architect")
	if err != nil {
		t.Fatal(err)
	}
	postedTo, _, err := h.chatSvc.PublishApprovalCard(ctx, "proj-1", "thread-1", dm.ID, "Run command: cat private.txt")
	if err != nil || postedTo != dm.ID {
		t.Fatalf("posted to %q, %v", postedTo, err)
	}
	snap, err := h.chatSvc.GetThreadSnapshot(ctx, "proj-1", "thread-1", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Messages) != 0 {
		t.Fatalf("private request reached the group chat: %+v", snap.Messages)
	}
}

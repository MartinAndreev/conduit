package pluginbridge_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appkanban "github.com/MartinAndreev/conduit/internal/app/kanban"
	"github.com/MartinAndreev/conduit/internal/app/pluginbridge"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	apppullrequests "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	approvalrules "github.com/MartinAndreev/conduit/internal/approvals/rules"
	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/chatinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/kanban"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/plugins"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/threads"
)

type catalog struct{}

func (catalog) ReadCatalog(context.Context) (projects.Catalog, error) {
	return projects.Catalog{Entries: []projects.CatalogEntry{{Project: projectdomain.Project{ID: "p1", Name: "Shop"}}}}, nil
}

type automations struct{ err error }

func (a automations) GlobalPaused(context.Context) (bool, error) { return false, a.err }

type botRunner struct {
	turns chan appchat.BotTurnRequest
	fail  atomic.Bool
	// slow turns end only with their context.
	slow   atomic.Bool
	answer atomic.Pointer[string]
}

func (r *botRunner) RunBotTurn(ctx context.Context, req appchat.BotTurnRequest) (appchat.BotTurnResult, error) {
	r.turns <- req
	if r.slow.Load() {
		<-ctx.Done()
		return appchat.BotTurnResult{}, ctx.Err()
	}
	if answer := r.answer.Load(); answer != nil {
		return appchat.BotTurnResult{ReplyText: *answer}, nil
	}
	if r.fail.Load() {
		return appchat.BotTurnResult{}, errors.New("no connection")
	}
	return appchat.BotTurnResult{ReplyText: "I am done."}, nil
}

// world has the services of the daemon with a real store and bus.
type world struct {
	t         *testing.T
	bus       *eventbus.Bus
	bridge    *pluginbridge.Bridge
	chat      *appchat.Service
	threads   *appthreads.Service
	cards     *appkanban.Service
	approvals *appapprovals.Service
	runner    *botRunner
	heard     chan plugins.Event
	thread    threads.Thread
	from      plugins.Caller
}

func newWorld(t *testing.T) *world {
	ctx, dir := context.Background(), t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(dir, "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	local := botsinfra.NewLocalStore(dir)
	entry := bots.LocalMappingEntry{HarnessID: configuration.Codex, ModelID: "gpt-5"}
	if err := local.WriteLocalMappings(ctx, bots.LocalMappingConfig{
		SchemaVersion: bots.CurrentMappingSchemaVersion,
		Tiers:         map[bots.ModelTier]bots.LocalMappingEntry{bots.TierFast: entry, bots.TierBalanced: entry, bots.TierReasoning: entry},
	}); err != nil {
		t.Fatal(err)
	}
	botsSvc := appbots.Service{Local: local, Repo: botsinfra.RepoLoader{}, Trust: store.BotTrust(), History: store.BotMemoryHistory()}

	w := &world{
		t: t, bus: eventbus.New("d1", eventbus.Options{}), runner: &botRunner{turns: make(chan appchat.BotTurnRequest, 20)},
		heard: make(chan plugins.Event, 200), from: plugins.Caller{ID: "acme.helper", Name: "Helper @coder"},
	}
	t.Cleanup(w.bus.Close)
	publish := func(kind string, payload any) {
		if _, err := w.bus.Publish(kind, payload); err != nil {
			t.Errorf("publish %s: %v", kind, err)
		}
	}
	w.chat = appchat.NewService(appchat.Service{
		Store: store.Chat(), Blobs: chatinfra.NewAttachmentStore(dir), Bots: botsSvc, Executor: w.runner, PublishLive: publish,
	})
	t.Cleanup(func() { _ = w.chat.Shutdown(context.Background()) })
	w.threads = appthreads.NewService(appthreads.Config{
		Store: store.Threads(), WorktreeCache: store.WorktreeCache(), Todos: store.Todos(), Handovers: store.Handovers(),
		CrossLinks: store.CrossLinks(), DataDir: dir, PublishLive: publish,
	})
	w.cards = appkanban.NewService(appkanban.Config{Store: store.Kanban(), Projects: catalog{}, Threads: w.threads, PublishLive: publish})
	w.approvals = &appapprovals.Service{Store: store.Approvals(), PublishLive: publish}
	w.bridge = &pluginbridge.Bridge{
		Catalog: catalog{}, ThreadService: w.threads, BotService: botsSvc, Chat: w.chat,
		Approvals: w.approvals, CardService: w.cards, Automations: automations{},
	}

	feed := pluginbridge.StartFeed(w.bus, w.chat, func(event plugins.Event) { w.heard <- event })
	t.Cleanup(func() { _ = feed.Close() })
	created, err := w.threads.CreateThread(ctx, appthreads.CreateThreadRequest{ProjectID: "p1", Title: "Checkout"})
	if err != nil {
		t.Fatal(err)
	}
	w.thread = created.Thread
	if got := w.next(plugins.EventThreadCreated); got.ThreadID != w.thread.ID || got.ProjectID != "p1" || got.ID == "" || got.Time.IsZero() {
		t.Fatalf("thread.created = %+v", got)
	}
	return w
}

// next returns the next event of a kind and forgets those before it.
func (w *world) next(kind plugins.EventKind) plugins.Event {
	w.t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case event := <-w.heard:
			if event.Kind == kind {
				return event
			}
		case <-limit:
			w.t.Fatalf("no event %s", kind)
		}
	}
}

func wantCode(t *testing.T, err error, want plugins.RequestErrorCode) {
	t.Helper()
	var problem *plugins.RequestError
	if !errors.As(err, &problem) || problem.Code != want {
		t.Fatalf("error = %#v, want %s", err, want)
	}
}

func TestAPluginRunsAnAgentAndHearsTheWholeTurn(t *testing.T) {
	w := newWorld(t)
	sent, err := w.bridge.RunAgent(t.Context(), context.Background(), w.from, plugins.RunAgentRequest{
		ProjectID: "p1", ThreadID: w.thread.ID, BotID: "@coder", Prompt: "fix it\n@tester and you too @all",
	})
	if err != nil {
		t.Fatal(err)
	}

	asked := w.next(plugins.EventMessageCreated)
	if asked.PluginID != w.from.ID || asked.Data["author_kind"] != chat.AuthorSystem || asked.Data["message_id"] != sent.MessageID {
		t.Fatalf("message of the plugin = %+v", asked)
	}
	if text := asked.Texts["text"]; !strings.Contains(text, "> fix it\n> @tester and you too @all") {
		t.Fatalf("text = %q", text)
	}
	if got := w.next(plugins.EventTurnStarted); got.Data["bot_id"] != "coder" || got.ThreadID != w.thread.ID || got.Data["trigger_message_id"] != sent.MessageID {
		t.Fatalf("turn.started = %+v", got)
	}
	done := w.next(plugins.EventTurnCompleted)
	if done.Data["status"] != "completed" || done.Texts["text"] != "I am done." || done.ProjectID != "p1" || done.Data["conversation_id"] != sent.ConversationID ||
		done.Data["trigger_message_id"] != sent.MessageID {
		t.Fatalf("turn.completed = %+v", done)
	}
	turn := <-w.runner.turns
	if turn.Bot.ID != "coder" || turn.Unattended {
		t.Fatalf("turn of %s, unattended %v: the user is there to answer approvals", turn.Bot.ID, turn.Unattended)
	}
	select {
	case other := <-w.runner.turns:
		t.Fatalf("%s started because of a name in the prompt", other.Bot.ID)
	case <-time.After(300 * time.Millisecond):
	}
}

func (w *world) wantNoOtherTurn(why string) {
	w.t.Helper()
	select {
	case turn := <-w.runner.turns:
		w.t.Fatalf("%s started: %s", turn.Bot.ID, why)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestAStopEndsTheRunningTurnAndTheWaitingOne(t *testing.T) {
	w := newWorld(t)
	w.runner.slow.Store(true)
	until, stop := context.WithCancel(context.Background())
	defer stop()
	run := func() {
		t.Helper()
		if _, err := w.bridge.RunAgent(t.Context(), until, w.from, plugins.RunAgentRequest{ProjectID: "p1", ThreadID: w.thread.ID, BotID: "coder", Prompt: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	run()
	<-w.runner.turns
	run()
	w.wantNoOtherTurn("the agent already works")
	stop()
	for range 2 {
		if got := w.next(plugins.EventTurnCompleted); got.Data["status"] != "canceled" || got.Texts["error"] != "" {
			t.Fatalf("turn.completed = %+v", got)
		}
	}
	w.wantNoOtherTurn("the user stopped the agents of the plugin")
}

func TestAnAgentOfAPluginCallsNoOther(t *testing.T) {
	w := newWorld(t)
	answer := "Done. @tester please check, and @all too."
	w.runner.answer.Store(&answer)
	if _, err := w.bridge.RunAgent(t.Context(), context.Background(), w.from, plugins.RunAgentRequest{ProjectID: "p1", ThreadID: w.thread.ID, BotID: "coder", Prompt: "x"}); err != nil {
		t.Fatal(err)
	}
	<-w.runner.turns
	w.next(plugins.EventTurnCompleted)
	w.wantNoOtherTurn("the plugin started one agent")
}

func TestAFailedTurnSaysWhy(t *testing.T) {
	w := newWorld(t)
	w.runner.fail.Store(true)
	sent, err := w.bridge.RunAgent(t.Context(), context.Background(), w.from, plugins.RunAgentRequest{ProjectID: "p1", ThreadID: w.thread.ID, BotID: "coder", Prompt: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.next(plugins.EventTurnCompleted); got.Data["status"] != "failed" || got.Data["trigger_message_id"] != sent.MessageID || !strings.Contains(got.Texts["error"], "no connection") {
		t.Fatalf("turn.completed = %+v", got)
	}
}

func TestAMessageOfAPluginStartsNoAgent(t *testing.T) {
	w := newWorld(t)
	sent, err := w.bridge.SendMessage(t.Context(), w.from, plugins.SendMessageRequest{ProjectID: "p1", ThreadID: w.thread.ID, Text: "@coder look"})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.next(plugins.EventMessageCreated); got.PluginID != w.from.ID || got.Texts["text"] != "@coder look" {
		t.Fatalf("message = %+v", got)
	}
	messages, err := w.bridge.Messages(t.Context(), plugins.ListMessagesRequest{ConversationID: sent.ConversationID, Limit: 10})
	if err != nil || len(messages) != 1 || messages[0].MessageID != sent.MessageID || messages[0].AuthorID != "plugin:acme.helper" {
		t.Fatalf("messages = %+v, %v", messages, err)
	}
	select {
	case turn := <-w.runner.turns:
		t.Fatalf("%s started", turn.Bot.ID)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestWhatDoesNotExistIsNotFound(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	_, err := w.bridge.Threads(ctx, "p2")
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.SendMessage(ctx, w.from, plugins.SendMessageRequest{ProjectID: "p1", ThreadID: "thr_none", Text: "a"})
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.SendMessage(ctx, w.from, plugins.SendMessageRequest{ProjectID: "p2", ThreadID: w.thread.ID, Text: "a"})
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.SendMessage(ctx, w.from, plugins.SendMessageRequest{Text: "a"})
	wantCode(t, err, plugins.RequestInvalidParams)
	_, err = w.bridge.RunAgent(ctx, context.Background(), w.from, plugins.RunAgentRequest{ProjectID: "p1", ThreadID: w.thread.ID, BotID: "nobody", Prompt: "a"})
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.Messages(ctx, plugins.ListMessagesRequest{ConversationID: "none", Limit: 1})
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.MoveCard(ctx, w.from, plugins.MoveCardRequest{ProjectID: "p1", CardID: "none", Status: "done"})
	wantCode(t, err, plugins.RequestNotFound)
	_, err = w.bridge.Cards(ctx, plugins.ListCardsRequest{ProjectID: "p1", Status: "later"})
	wantCode(t, err, plugins.RequestInvalidParams)

	if _, err = w.threads.ArchiveThread(ctx, "p1", w.thread.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.next(plugins.EventThreadArchived); got.ThreadID != w.thread.ID {
		t.Fatalf("thread.archived = %+v", got)
	}
	_, err = w.bridge.RunAgent(ctx, context.Background(), w.from, plugins.RunAgentRequest{ProjectID: "p1", ThreadID: w.thread.ID, BotID: "coder", Prompt: "a"})
	wantCode(t, err, plugins.RequestNotFound)
}

func TestCardsOfAPlugin(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	card, err := w.bridge.CreateCard(ctx, plugins.CreateCardRequest{ProjectID: "p1", Title: "Broken build", Labels: []string{"ci"}})
	if err != nil || card.Status != string(kanban.StatusBacklog) {
		t.Fatalf("card = %+v, %v", card, err)
	}
	if got := w.next(plugins.EventCardCreated); got.Data["card_id"] != card.CardID || got.CardTitle != "Broken build" || got.Data["title"] != nil || got.ProjectID != "p1" {
		t.Fatalf("card.created = %+v", got)
	}
	moved, err := w.bridge.MoveCard(ctx, w.from, plugins.MoveCardRequest{ProjectID: "p1", CardID: card.CardID, Status: string(kanban.StatusInProgress)})
	if err != nil || moved.Status != string(kanban.StatusInProgress) {
		t.Fatalf("moved = %+v, %v", moved, err)
	}
	if got := w.next(plugins.EventCardMoved); got.Data["from_status"] != string(kanban.StatusBacklog) || got.Data["status"] != kanban.StatusInProgress {
		t.Fatalf("card.moved = %+v", got)
	}
	second, err := w.bridge.CreateCard(ctx, plugins.CreateCardRequest{ProjectID: "p1", Title: "Second"})
	if err != nil {
		t.Fatal(err)
	}
	// A plugin does not choose the place: a card goes to the end of a new column, and stays in its own.
	for _, id := range []string{second.CardID, card.CardID} {
		if _, err = w.bridge.MoveCard(ctx, w.from, plugins.MoveCardRequest{ProjectID: "p1", CardID: id, Status: string(kanban.StatusInProgress)}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := w.bridge.Cards(ctx, plugins.ListCardsRequest{ProjectID: "p1", Status: string(kanban.StatusInProgress)}); err != nil ||
		len(got) != 2 || got[0].CardID != card.CardID || got[1].CardID != second.CardID {
		t.Fatalf("order = %+v, %v", got, err)
	}
	title := "Fixed build"
	if _, err = w.cards.UpdateCard(ctx, appkanban.UpdateCardRequest{ProjectID: "p1", CardID: card.CardID, Title: &title}); err != nil {
		t.Fatal(err)
	}
	if got := w.next(plugins.EventCardUpdated); got.CardTitle != title {
		t.Fatalf("card.updated = %+v", got)
	}
	for status, want := range map[string]int{"": 2, string(kanban.StatusInProgress): 2, string(kanban.StatusBacklog): 0} {
		if got, err := w.bridge.Cards(ctx, plugins.ListCardsRequest{ProjectID: "p1", Status: status}); err != nil || len(got) != want {
			t.Fatalf("cards with status %q = %+v, %v", status, got, err)
		}
	}
}

func TestApprovalsAreToldButNotTheirArguments(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	args := `{"body":"Looks good","pr_id":"42","provider":"github"}`
	pending, err := w.approvals.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID: "p1", ThreadID: w.thread.ID, BotID: "coder", ToolName: domainmcp.ToolPRComment, CanonicalArgsJSON: args,
		BindingHash: approvalrules.ComputeBindingHash(domainmcp.ToolPRComment, args, "p1", w.thread.ID, "coder"),
	})
	if err != nil {
		t.Fatal(err)
	}
	asked := w.next(plugins.EventApprovalRequested)
	if asked.Data["approval_id"] != pending.ApprovalID || asked.Texts["text"] == "" || asked.Data["text"] != nil {
		t.Fatalf("approval.requested = %+v", asked)
	}
	items, err := w.bridge.WaitingApprovals(ctx)
	if err != nil || len(items) != 1 || items[0].Project.Name != "Shop" || items[0].Thread.Title != "Checkout" {
		t.Fatalf("waiting = %+v, %v", items, err)
	}
	if _, err = w.approvals.Dismiss(ctx, appapprovals.DismissRequest{ApprovalID: pending.ApprovalID}); err != nil {
		t.Fatal(err)
	}
	if got := w.next(plugins.EventApprovalResolved); got.Data["status"] != "dismissed" {
		t.Fatalf("approval.resolved = %+v", got)
	}

	// Approving gives one event, not one for each step of the execution.
	for _, status := range []domainapprovals.Status{domainapprovals.StatusExecuting, domainapprovals.StatusExecuted} {
		_, _ = w.bus.Publish(appapprovals.EventApprovalUpdated, domainapprovals.ApprovalCard{ID: "a2", ProjectID: "p1", Status: status})
	}
	if got := w.next(plugins.EventApprovalResolved); got.Data["status"] != "approved" {
		t.Fatalf("approval.resolved = %+v", got)
	}
	_, _ = w.bus.Publish(appthreads.EventThreadCreated, threads.Thread{ID: "end"})
	if got := <-w.heard; got.Kind != plugins.EventThreadCreated {
		t.Fatalf("one approval gave two events: %+v", got)
	}
}

func TestPullRequestEvents(t *testing.T) {
	w := newWorld(t)
	_, _ = w.bus.Publish(apppullrequests.EventCIFailed, apppullrequests.CIFailure{ProjectID: "p1", ThreadID: "t", Branch: "b", PRNumber: 7, Checks: []string{"lint", "test"}})
	got := w.next(plugins.EventCIFailed)
	if got.Data["number"] != 7 || got.Data["branch"] != "b" || !slices.Equal(got.Data["checks"].([]string), []string{"lint", "test"}) {
		t.Fatalf("ci.failed = %+v", got)
	}
	_, _ = w.bus.Publish(apppullrequests.EventPRUpdated, map[string]any{"project_id": "p1", "provider": "github", "number": 7, "action": "merged"})
	if got = w.next(plugins.EventPRUpdated); got.Data["action"] != "merged" || got.Data["number"] != 7 {
		t.Fatalf("pr.updated = %+v", got)
	}
}

func TestLongTextsAreCutAndUnknownPayloadsDoNoHarm(t *testing.T) {
	w := newWorld(t)
	conversation, err := w.chat.OpenGroupChat(t.Context(), "p1", w.thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.bus.Publish(appchat.EventChatMessageCreated, []int{1})
	_, _ = w.bus.Publish(appchat.EventChatMessageCreated, chat.Message{ConversationID: "gone"})
	_, _ = w.bus.Publish(appchat.EventChatMessageCreated, chat.Message{ID: "m", ConversationID: conversation.ID, Content: strings.Repeat("я", 20<<10)})
	if got := w.next(plugins.EventMessageCreated); got.Data["message_id"] != "m" || len(got.Texts["text"]) > 17<<10 {
		t.Fatalf("%d bytes of text", len(got.Texts["text"]))
	}
}

func TestUnreadablePauseCountsAsPaused(t *testing.T) {
	bridge := pluginbridge.Bridge{Automations: automations{err: errors.New("disk")}}
	if !bridge.AutomationsPaused(t.Context()) {
		t.Fatal("a plugin may start agents although the pause is not known")
	}
}

func TestASlowListenerMissesNothingThatIsStillKept(t *testing.T) {
	const events = 3000 // more than a subscriber may have waiting
	bus := eventbus.New("d1", eventbus.Options{})
	defer bus.Close()
	release, heard := make(chan struct{}), make(chan string, events)
	feed := pluginbridge.StartFeed(bus, nil, func(event plugins.Event) {
		<-release
		heard <- event.ThreadID
	})
	defer func() { _ = feed.Close() }()
	for i := range events {
		_, _ = bus.Publish(appthreads.EventThreadCreated, threads.Thread{ID: fmt.Sprint(i)})
	}
	close(release)
	for i := range events {
		select {
		case got := <-heard:
			if got != fmt.Sprint(i) {
				t.Fatalf("event %d is %s", i, got)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("event %d never came", i)
		}
	}
}

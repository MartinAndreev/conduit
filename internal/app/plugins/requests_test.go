package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

type fakeConduit struct {
	mu     sync.Mutex
	paused bool
	runs   []domain.RunAgentRequest
	untils []context.Context
	sent   []domain.SendMessageRequest
	from   []domain.Caller
}

func newFakeConduit() *fakeConduit { return &fakeConduit{} }

func (c *fakeConduit) pause(paused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused = paused
}

func (c *fakeConduit) Names(_ context.Context, projectID, threadID string) (*domain.NamedRef, *domain.ThreadRef) {
	if projectID == "" {
		return nil, nil
	}
	return &domain.NamedRef{ID: projectID, Name: "Shop"}, &domain.ThreadRef{ID: threadID, Title: "Checkout"}
}

func (c *fakeConduit) AutomationsPaused(context.Context) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

func (c *fakeConduit) Projects(context.Context) ([]domain.NamedRef, error) {
	return []domain.NamedRef{{ID: "p1", Name: "Shop"}}, nil
}

func (c *fakeConduit) Threads(_ context.Context, projectID string) ([]domain.ThreadItem, error) {
	if projectID != "p1" {
		return nil, &domain.RequestError{Code: domain.RequestNotFound, Message: "no such project"}
	}
	return []domain.ThreadItem{{ID: "t1", Title: "Checkout"}}, nil
}

func (c *fakeConduit) Bots(context.Context, string) ([]domain.NamedRef, error) { return nil, nil }

func (c *fakeConduit) WaitingApprovals(context.Context) ([]domain.ApprovalItem, error) {
	return []domain.ApprovalItem{{ApprovalID: "a1", Tool: "shell", Text: "rm -rf"}}, nil
}

func (c *fakeConduit) Messages(_ context.Context, req domain.ListMessagesRequest) ([]domain.MessageItem, error) {
	return []domain.MessageItem{{MessageID: fmt.Sprint(req.Limit)}}, nil
}

func (c *fakeConduit) SendMessage(_ context.Context, from domain.Caller, req domain.SendMessageRequest) (domain.SentMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent, c.from = append(c.sent, req), append(c.from, from)
	return domain.SentMessage{MessageID: "m1"}, nil
}

func (c *fakeConduit) Cards(context.Context, domain.ListCardsRequest) ([]domain.CardItem, error) {
	return []domain.CardItem{}, nil
}

func (c *fakeConduit) CreateCard(_ context.Context, req domain.CreateCardRequest) (domain.CardItem, error) {
	return domain.CardItem{Title: req.Title}, nil
}

func (c *fakeConduit) MoveCard(_ context.Context, _ domain.Caller, req domain.MoveCardRequest) (domain.CardItem, error) {
	return domain.CardItem{CardID: req.CardID, Status: req.Status, Title: "secret plan", Description: "why", Labels: []string{"x"}}, nil
}

func (c *fakeConduit) RunAgent(_, until context.Context, from domain.Caller, req domain.RunAgentRequest) (domain.SentMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.runs, c.from, c.untils = append(c.runs, req), append(c.from, from), append(c.untils, until)
	return domain.SentMessage{ConversationID: "c1", MessageID: "m2"}, nil
}

func running(t *testing.T, permissions ...domain.Permission) (*listenerFixture, *scriptedPlugin) {
	f := newListener(t, "always", permissions...)
	f.reopen(domain.StateRunning)
	return f, play(f.launcher.last(), nil)
}

func TestRequestsNeedTheirPermission(t *testing.T) {
	f, plugin := running(t, domain.PermissionThreadsRead)
	if got := plugin.ask(t, domain.RequestListThreads, `{"project_id":"p1"}`); string(got.Result) != `[{"id":"t1","title":"Checkout","status":""}]` {
		t.Fatalf("threads = %s, %+v", got.Result, got.Error)
	}
	if got := plugin.ask(t, domain.RequestListApprovals, `{}`); strings.Contains(string(got.Result), "rm -rf") || !strings.Contains(string(got.Result), "a1") {
		t.Fatalf("a plugin that may not read messages sees %s", got.Result)
	}
	for method, want := range map[domain.RequestMethod]domain.RequestErrorCode{
		domain.RequestSendMessage: domain.RequestPermissionDenied, domain.RequestRunAgent: domain.RequestPermissionDenied,
		domain.RequestNotify: domain.RequestPermissionDenied, "conduit.approvals.approve": domain.RequestUnknownMethod,
	} {
		if got := plugin.ask(t, method, `{"title":"a","text":"b","prompt":"c"}`); got.code() != want {
			t.Errorf("%s: %q, want %q", method, got.code(), want)
		}
	}
	if got := plugin.ask(t, domain.RequestListThreads, `{"project_id":"p2"}`); got.code() != domain.RequestNotFound {
		t.Errorf("unknown project: %+v", got.Error)
	}
	if got := plugin.ask(t, domain.RequestListThreads, `{"project_id":7}`); got.code() != domain.RequestInvalidParams {
		t.Errorf("wrong type: %+v", got.Error)
	}
	if len(f.conduit.sent)+len(f.conduit.runs)+len(f.windows()) != 0 {
		t.Fatal("something was done without permission")
	}
}

func TestRequestsAreLimited(t *testing.T) {
	f, plugin := running(t, domain.PermissionThreadsRead)
	for i := range requestsPerMinute {
		if got := plugin.ask(t, domain.RequestListProjects, `{}`); got.Error != nil {
			t.Fatalf("request %d: %+v", i, got.Error)
		}
	}
	if got := plugin.ask(t, domain.RequestListProjects, `{}`); got.code() != domain.RequestRateLimited {
		t.Fatalf("over the limit: %+v", got)
	}
	// A restart gives no new limit.
	if _, err := f.svc.Restart(t.Context(), trackerID); err != nil {
		t.Fatal(err)
	}
	plugin = play(f.launcher.last(), nil)
	if got := plugin.ask(t, domain.RequestListProjects, `{}`); got.code() != domain.RequestRateLimited {
		t.Fatalf("after a restart: %+v", got)
	}
	f.pass(time.Second)
	if got := plugin.ask(t, domain.RequestListProjects, `{}`); got.Error != nil {
		t.Fatalf("a second later: %+v", got.Error)
	}
}

func TestAPluginStartsAgentsUnderLimits(t *testing.T) {
	const run = `{"project_id":"p1","thread_id":"t1","bot_id":"builder","prompt":"fix it"}`
	f, plugin := running(t, domain.PermissionAgentsRun)

	if got := plugin.ask(t, domain.RequestRunAgent, `{"project_id":"p1","prompt":" "}`); got.code() != domain.RequestInvalidParams {
		t.Fatalf("no prompt: %+v", got.Error)
	}
	f.conduit.pause(true)
	if got := plugin.ask(t, domain.RequestRunAgent, run); got.code() != domain.RequestAgentsPaused {
		t.Fatalf("while automations are paused: %+v", got.Error)
	}
	f.conduit.pause(false)
	if snap, err := f.svc.SetAgentStarts(trackerID, false); err != nil || !snap.AgentStartsStopped {
		t.Fatalf("stop: %+v, %v", snap.AgentStartsStopped, err)
	}
	if got := plugin.ask(t, domain.RequestRunAgent, run); got.code() != domain.RequestAgentsPaused {
		t.Fatalf("while the user stopped it: %+v", got.Error)
	}
	if len(f.conduit.runs) != 0 {
		t.Fatal("an agent started")
	}
	if _, err := f.svc.SetAgentStarts(trackerID, true); err != nil {
		t.Fatal(err)
	}

	for range rules.MaxAgentStartsPerHour {
		if got := plugin.ask(t, domain.RequestRunAgent, run); got.Error != nil {
			t.Fatalf("run: %+v", got.Error)
		}
	}
	if got := plugin.ask(t, domain.RequestRunAgent, run); got.code() != domain.RequestRateLimited {
		t.Fatalf("over the hourly limit: %+v", got.Error)
	}
	if len(f.conduit.runs) != rules.MaxAgentStartsPerHour || f.conduit.from[0] != (domain.Caller{ID: trackerID, Name: "Tracker"}) {
		t.Fatalf("%d agents started by %+v", len(f.conduit.runs), f.conduit.from)
	}

	// A new daemon still counts the starts of the old one.
	_ = f.svc.Shutdown(t.Context())
	f.reopen(domain.StateRunning)
	plugin = play(f.launcher.last(), nil)
	if got := plugin.ask(t, domain.RequestRunAgent, run); got.code() != domain.RequestRateLimited {
		t.Fatalf("over the hourly limit after a restart of the daemon: %+v", got.Error)
	}
	f.pass(time.Hour)
	if got := plugin.ask(t, domain.RequestRunAgent, run); got.Error != nil {
		t.Fatalf("an hour later: %+v", got.Error)
	}
}

func TestAStopEndsTheAgentsThatThePluginStarted(t *testing.T) {
	const run = `{"project_id":"p1","thread_id":"t1","bot_id":"builder","prompt":"fix it"}`
	f, plugin := running(t, domain.PermissionAgentsRun)
	start := func() context.Context {
		t.Helper()
		if got := plugin.ask(t, domain.RequestRunAgent, run); got.Error != nil {
			t.Fatalf("run: %+v", got.Error)
		}
		until := f.conduit.untils[len(f.conduit.untils)-1]
		if until.Err() != nil {
			t.Fatal("the turn is over before it began")
		}
		return until
	}
	stops := map[string]func() error{
		"the user stops the starts": func() error {
			_, err := f.svc.SetAgentStarts(trackerID, false)
			return err
		},
		"all automations are paused": func() error { f.svc.StopAgents(); return nil },
	}
	for name, stop := range stops {
		until := start()
		if err := stop(); err != nil {
			t.Fatal(err)
		}
		if until.Err() == nil {
			t.Errorf("%s, but the agent works on", name)
		}
		if _, err := f.svc.SetAgentStarts(trackerID, true); err != nil {
			t.Fatal(err)
		}
	}
	until := start()
	if _, err := f.svc.Restart(t.Context(), trackerID); err != nil || until.Err() != nil {
		t.Fatalf("a restart of the plugin ended its agent: %v", err)
	}
	if _, err := f.svc.SetEnabled(t.Context(), trackerID, false); err != nil || until.Err() == nil {
		t.Fatalf("the agent of a plugin that is off works on: %v", err)
	}
}

func TestAMovedCardShowsOnlyWhatThePluginMayRead(t *testing.T) {
	const move = `{"project_id":"p1","card_id":"k1","status":"done"}`
	_, plugin := running(t, domain.PermissionCardsWrite)
	if got := plugin.ask(t, domain.RequestMoveCard, move); got.Error != nil || strings.Contains(string(got.Result), "secret") || !strings.Contains(string(got.Result), "k1") {
		t.Fatalf("without cards.read: %s, %+v", got.Result, got.Error)
	}
	_, plugin = running(t, domain.PermissionCardsWrite, domain.PermissionCardsRead)
	if got := plugin.ask(t, domain.RequestMoveCard, move); !strings.Contains(string(got.Result), "secret") {
		t.Fatalf("with cards.read: %s", got.Result)
	}
}

func TestTheStopOfAgentStartsOutlivesTheDaemon(t *testing.T) {
	f, _ := running(t, domain.PermissionAgentsRun)
	if _, err := f.svc.SetAgentStarts(trackerID, false); err != nil {
		t.Fatal(err)
	}
	_ = f.svc.Shutdown(t.Context())
	f.reopen(domain.StateRunning)
	if !f.get(f.svc).AgentStartsStopped {
		t.Fatal("a new daemon forgot that the user stopped it")
	}
}

func TestNotificationsAreCheckedAndShown(t *testing.T) {
	f, plugin := running(t, domain.PermissionNotificationsCreate)
	for _, params := range []string{`{"title":" "}`, `{"title":"a","level":"panic"}`} {
		if got := plugin.ask(t, domain.RequestNotify, params); got.code() != domain.RequestInvalidParams {
			t.Errorf("%s: %+v", params, got.Error)
		}
	}
	long, _ := json.Marshal(map[string]string{"title": strings.Repeat("я", 500), "text": "done", "project_id": "p1"})
	if got := plugin.ask(t, domain.RequestNotify, string(long)); got.Error != nil {
		t.Fatal(got.Error)
	}
	got := f.windows()
	if len(got) != 1 || got[0].kind != NotificationEvent || got[0].payload["plugin_name"] != "Tracker" || got[0].payload["level"] != domain.NotifyInfo {
		t.Fatalf("shown = %+v", got)
	}
	if title := []rune(got[0].payload["title"].(string)); len(title) != maxNotifyTitleRunes {
		t.Fatalf("the title has %d characters", len(title))
	}
}

func TestPanelMessagesGoOnlyToOpenPanels(t *testing.T) {
	f := newPanelFixture(t, "")
	var mu sync.Mutex
	var sent []map[string]any
	f.svc.publishTransient = func(_ string, payload any) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, payload.(map[string]any))
	}
	f.svc.UseConduit(newFakeConduit())
	plugin := play(f.launcher.last(), nil)
	if got := plugin.ask(t, domain.RequestSendToPanel, `{"name":"rows","data":1}`); got.Error != nil {
		t.Fatal(got.Error)
	}
	if len(sent) != 0 {
		t.Fatal("a message was sent although no panel is open")
	}
	f.openPanel(OpenPanelRequest{PanelID: "main"})
	if got := plugin.ask(t, domain.RequestSendToPanel, `{"name":"rows","data":{"a":[1]}}`); got.Error != nil {
		t.Fatal(got.Error)
	}
	if len(sent) != 1 || sent[0]["plugin_id"] != viewerID || sent[0]["name"] != "rows" || string(sent[0]["data"].(json.RawMessage)) != `{"a":[1]}` {
		t.Fatalf("sent = %+v", sent)
	}
	big := `{"name":"rows","data":"` + strings.Repeat("x", maxPanelMessageBytes) + `"}`
	for _, params := range []string{`{"name":"no spaces"}`, big} {
		if got := plugin.ask(t, domain.RequestSendToPanel, params); got.code() != domain.RequestInvalidParams {
			t.Errorf("%.40s: %+v", params, got.Error)
		}
	}
	for i := 0; ; i++ {
		got := plugin.ask(t, domain.RequestSendToPanel, `{"name":"rows"}`)
		if got.code() == domain.RequestRateLimited {
			break
		}
		if i > panelMessageBurst {
			t.Fatal("panel messages have no limit")
		}
	}
}

func TestAskedMessagesAreLimited(t *testing.T) {
	_, plugin := running(t, domain.PermissionMessagesRead, domain.PermissionMessagesSend)
	if got := plugin.ask(t, domain.RequestListMessages, `{"conversation_id":"c","limit":100000}`); !strings.Contains(string(got.Result), `"message_id":"100"`) {
		t.Fatalf("limit = %s", got.Result)
	}
	long := `{"project_id":"p1","thread_id":"t1","text":"` + strings.Repeat("x", maxRequestTextBytes+1) + `"}`
	if got := plugin.ask(t, domain.RequestSendMessage, long); got.code() != domain.RequestInvalidParams {
		t.Fatalf("long text: %+v", got.Error)
	}
}

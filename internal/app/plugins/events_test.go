package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

const listenerManifest = `{"schema_version":2,"id":"acme.tracker","name":"Tracker","version":"1.0.0","execution":"trusted-process",
	"permissions":[%s],"events":["message.created","ci.failed"],
	"backend":{"transport":"stdio_jsonrpc","command":"tracker","start":"%s","max_restarts":2,"methods":[{"name":"echo","access":"read"}]},
	"contributes":{"tools":[{"name":"echo","access":"read","method":"echo","description":"says it","input_schema":{"type":"object"}}]}}`

// scriptedPlugin plays the process of a plugin that hears events and asks Conduit.
type scriptedPlugin struct {
	process *fakeProcess
	events  chan domain.EventMessage
	// hold keeps the answers to events until something comes in.
	hold chan struct{}

	mu      sync.Mutex
	asked   int
	answers map[int]chan scriptedAnswer
}

type scriptedAnswer struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
		Data    struct {
			Code domain.RequestErrorCode `json:"code"`
		} `json:"data"`
	} `json:"error"`
}

func (a scriptedAnswer) code() domain.RequestErrorCode {
	if a.Error == nil {
		return ""
	}
	return a.Error.Data.Code
}

func play(p *fakeProcess, hold chan struct{}) *scriptedPlugin {
	s := &scriptedPlugin{process: p, events: make(chan domain.EventMessage, 1000), hold: hold, answers: map[int]chan scriptedAnswer{}}
	go s.run()
	return s
}

func (s *scriptedPlugin) send(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintln(s.process.outW, line)
}

func (s *scriptedPlugin) run() {
	lines := bufio.NewScanner(s.process.inR)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			scriptedAnswer
		}
		if json.Unmarshal(lines.Bytes(), &message) != nil {
			continue
		}
		switch message.Method {
		case "":
			var id int
			_ = json.Unmarshal(message.ID, &id)
			s.mu.Lock()
			waiting := s.answers[id]
			s.mu.Unlock()
			waiting <- message.scriptedAnswer
		case "events.handle":
			var event domain.EventMessage
			_ = json.Unmarshal(message.Params, &event)
			s.events <- event
			go func() {
				if s.hold != nil {
					<-s.hold
				}
				if event.Data["fail"] == true {
					s.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":1,"message":"cannot"}}`, message.ID))
					return
				}
				s.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, message.ID))
			}()
		case "health.ping":
			s.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{}}`, message.ID))
		case "echo":
			s.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, message.ID, message.Params))
		}
	}
}

func (s *scriptedPlugin) ask(t *testing.T, method domain.RequestMethod, params string) scriptedAnswer {
	t.Helper()
	s.mu.Lock()
	s.asked++
	id, answer := s.asked, make(chan scriptedAnswer, 1)
	s.answers[id] = answer
	s.mu.Unlock()
	s.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
	select {
	case got := <-answer:
		return got
	case <-time.After(5 * time.Second):
		t.Fatalf("%s got no answer", method)
		return scriptedAnswer{}
	}
}

func (s *scriptedPlugin) next(t *testing.T) domain.EventMessage {
	t.Helper()
	select {
	case event := <-s.events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("no event came")
		return domain.EventMessage{}
	}
}

func (s *scriptedPlugin) wantSilence(t *testing.T) {
	t.Helper()
	select {
	case event := <-s.events:
		t.Fatalf("unexpected event %+v", event)
	case <-time.After(50 * time.Millisecond):
	}
}

type shown struct {
	kind    string
	payload map[string]any
}

type listenerFixture struct {
	*fixture
	svc     *Service
	conduit *fakeConduit
	mu      sync.Mutex
	now     time.Time
	shown   []shown
}

func (f *listenerFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *listenerFixture) pass(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func (f *listenerFixture) windows() []shown {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.shown)
}

// newListener has an approved plugin that is on. It is running when start is "always".
func newListener(t *testing.T, start string, permissions ...domain.Permission) *listenerFixture {
	f := &listenerFixture{fixture: newFixture(t), conduit: newFakeConduit(), now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	quoted := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		quoted = append(quoted, `"`+string(permission)+`"`)
	}
	f.write("plugin.json", fmt.Sprintf(listenerManifest, strings.Join(quoted, ","), start))
	f.cfg.DataDir = filepath.Join(t.TempDir(), "plugins-data")
	f.cfg.Now = f.clock
	f.cfg.AutoRestart = true
	f.cfg.PublishTransient = func(kind string, payload any) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.shown = append(f.shown, shown{kind, payload.(map[string]any)})
	}
	first := NewService(f.cfg)
	f.approve(first)
	f.enable(first)
	_ = first.Shutdown(context.Background())
	return f
}

// reopen starts the service like a new daemon does.
func (f *listenerFixture) reopen(want domain.LifecycleState) {
	f.t.Helper()
	f.svc = f.open()
	f.svc.UseConduit(f.conduit)
	f.wait("the plugin to be "+string(want), func() bool { return f.get(f.svc).State == want })
}

func messageEvent(id, author string) domain.Event {
	return domain.Event{
		ID: id, Kind: domain.EventMessageCreated, ProjectID: "p1", ThreadID: "t1", PluginID: author,
		Data: map[string]any{"message_id": id}, Texts: map[string]string{"text": "hello " + id},
	}
}

func TestEventsComeInOrderWithNames(t *testing.T) {
	f := newListener(t, "always", domain.PermissionMessagesRead)
	f.reopen(domain.StateRunning)
	plugin := play(f.launcher.last(), nil)

	f.svc.Hear(domain.Event{ID: "x", Kind: domain.EventCardMoved})
	f.svc.Hear(messageEvent("own", trackerID))
	for i := range 20 {
		f.svc.Hear(messageEvent(fmt.Sprint(i), ""))
	}
	for i := range 20 {
		got := plugin.next(t)
		if got.ID != fmt.Sprint(i) || got.Data["text"] != "hello "+got.ID {
			t.Fatalf("event %d = %+v", i, got)
		}
		if got.Project == nil || got.Project.Name != "Shop" || got.Thread == nil || got.Thread.Title != "Checkout" {
			t.Fatalf("event without names: %+v", got)
		}
	}
	plugin.wantSilence(t)
}

func TestEventsHaveNoTextsWithoutThePermission(t *testing.T) {
	f := newListener(t, "always")
	f.reopen(domain.StateRunning)
	plugin := play(f.launcher.last(), nil)
	f.svc.Hear(messageEvent("1", ""))
	if got := plugin.next(t); got.Data["message_id"] != "1" || got.Data["text"] != nil {
		t.Fatalf("event = %+v", got)
	}
}

func TestASlowPluginLosesTheOldestEventsAndHearsHowMany(t *testing.T) {
	f := newListener(t, "always")
	f.reopen(domain.StateRunning)
	hold := make(chan struct{})
	plugin := play(f.launcher.last(), hold)

	f.svc.Hear(messageEvent("first", ""))
	plugin.next(t)
	const over = 7
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		for i := range maxWaitingEvents + over {
			f.svc.Hear(messageEvent(fmt.Sprint(i), ""))
		}
	}()
	select {
	case <-heard:
	case <-time.After(5 * time.Second):
		t.Fatal("a slow plugin holds up the daemon")
	}
	close(hold)
	if got := plugin.next(t); got.Missed != over || got.ID != fmt.Sprint(over) {
		t.Fatalf("after the overflow: %+v", got)
	}
	if got := plugin.next(t); got.Missed != 0 {
		t.Fatalf("the missed events are told twice: %+v", got)
	}
}

func TestAnEventThatFailsIsLoggedAndTheNextOneComes(t *testing.T) {
	f := newListener(t, "always")
	f.reopen(domain.StateRunning)
	plugin := play(f.launcher.last(), nil)
	f.svc.Hear(domain.Event{ID: "1", Kind: domain.EventCIFailed, Data: map[string]any{"fail": true}})
	f.svc.Hear(domain.Event{ID: "2", Kind: domain.EventCIFailed})
	plugin.next(t)
	if got := plugin.next(t); got.ID != "2" {
		t.Fatalf("event = %+v", got)
	}
	f.wait("the note in the log", func() bool {
		return strings.Contains(strings.Join(f.get(f.svc).StderrTail, "\n"), "the event ci.failed was not handled")
	})
}

func TestAPluginThatIsOffHearsNothing(t *testing.T) {
	f := newListener(t, "always")
	f.reopen(domain.StateRunning)
	plugin := play(f.launcher.last(), nil)
	if _, err := f.svc.SetEnabled(t.Context(), trackerID, false); err != nil {
		t.Fatal(err)
	}
	f.svc.Hear(messageEvent("1", ""))
	plugin.wantSilence(t)
}

func TestOnDemandSleepsUntilThereIsWork(t *testing.T) {
	f := newListener(t, "on_demand")
	f.cfg.IdleAfter = 200 * time.Millisecond
	before := f.launcher.count()
	f.reopen(domain.StateSleeping)
	if tools := f.svc.AgentTools(); len(tools) != 1 {
		t.Fatalf("agents do not see the tools of a sleeping plugin: %+v", tools)
	}
	if f.launcher.count() != before {
		t.Fatal("the process started without work")
	}

	// Many callers at once wake one process.
	f.launcher.onStart(func(p *fakeProcess) { play(p, nil) })
	var calls sync.WaitGroup
	for range 10 {
		calls.Go(func() {
			if got, err := f.svc.CallBackend(t.Context(), trackerID, "echo", json.RawMessage(`{"a":1}`)); err != nil || string(got) != `{"a":1}` {
				t.Errorf("echo = %s, %v", got, err)
			}
		})
	}
	calls.Wait()
	if got := f.launcher.count() - before; got != 1 {
		t.Fatalf("%d processes started", got)
	}
	f.wait("the process to sleep again", func() bool { return f.get(f.svc).State == domain.StateSleeping })

	var plugin *scriptedPlugin
	ready := make(chan struct{})
	f.launcher.onStart(func(p *fakeProcess) { plugin = play(p, nil); close(ready) })
	f.svc.Hear(messageEvent("1", ""))
	<-ready
	if got := plugin.next(t); got.ID != "1" {
		t.Fatalf("event = %+v", got)
	}
}

func TestAHealthCheckWakesASleepingPlugin(t *testing.T) {
	f := newListener(t, "on_demand")
	f.reopen(domain.StateSleeping)
	before := f.launcher.count()
	f.launcher.onStart(func(p *fakeProcess) { play(p, nil) })
	got, err := f.svc.HealthCheck(t.Context(), trackerID)
	if err != nil || got.State != domain.StateRunning || f.launcher.count() != before+1 {
		t.Fatalf("health = %s, %v after %d starts", got.State, err, f.launcher.count()-before)
	}
}

func TestOnDemandStopsStartingAfterTooManyCrashes(t *testing.T) {
	f := newListener(t, "on_demand")
	f.reopen(domain.StateSleeping)
	before := f.launcher.count()
	f.launcher.onStart(func(p *fakeProcess) {
		go func() {
			bufio.NewScanner(p.inR).Scan()
			p.exit(3)
		}()
	})
	for range 8 {
		if _, err := f.svc.CallBackend(t.Context(), trackerID, "echo", nil); err == nil {
			t.Fatal("a crashing plugin answered")
		}
		f.wait("the crash to be noticed", func() bool { return f.get(f.svc).State != domain.StateRunning })
	}
	// The first start and max_restarts more.
	if got := f.launcher.count() - before; got != 3 {
		t.Fatalf("the process started %d times", got)
	}
	if tools := f.svc.AgentTools(); len(tools) != 0 {
		t.Fatalf("agents still see tools that cannot work: %+v", tools)
	}

	// The user starts it by hand and it works again.
	f.launcher.onStart(func(p *fakeProcess) { play(p, nil) })
	if _, err := f.svc.Restart(t.Context(), trackerID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CallBackend(t.Context(), trackerID, "echo", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
}

func TestTheProcessGetsItsOwnFolder(t *testing.T) {
	f := newListener(t, "always")
	f.reopen(domain.StateRunning)
	folder := filepath.Join(f.svc.PluginDataDir(trackerID), "process")
	if info, err := os.Stat(folder); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder: %v, %v", info, err)
	}
	if env := f.launcher.lastSpec().Env; !slices.Contains(env, "CONDUIT_PLUGIN_DATA="+folder) {
		t.Fatalf("the process does not know its folder: %v", env)
	}
}

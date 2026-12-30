package pluginsinfra

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/process"
)

type askedByFake struct {
	Answer json.RawMessage `json:"answer"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Code plugins.RequestErrorCode `json:"code"`
		} `json:"data"`
	} `json:"error"`
}

// ask makes the fake plugin send a request to Conduit.
func ask(t *testing.T, host *ProcessHost, method string, params any) askedByFake {
	t.Helper()
	var out askedByFake
	if err := host.Call(t.Context(), "ask", map[string]any{"method": method, "params": params}, &out); err != nil {
		t.Fatalf("ask %s: %v", method, err)
	}
	return out
}

func TestAPluginAsksConduit(t *testing.T) {
	const secret = "s3cret-token"
	host, _ := startFake(t, fakeOptions{mode: "plugin", secret: secret, answer: func(_ context.Context, method plugins.RequestMethod, params json.RawMessage) (any, error) {
		switch method {
		case "conduit.echo":
			return params, nil
		case "conduit.nothing":
			return nil, nil
		case "conduit.limited":
			return nil, &plugins.RequestError{Code: plugins.RequestRateLimited, Message: "too often"}
		case "conduit.broken":
			return nil, errors.New("disk")
		}
		return nil, &plugins.RequestError{Code: plugins.RequestUnknownMethod, Message: "no such method"}
	}})

	got := ask(t, host, "conduit.echo", map[string]any{"text": "the token is " + secret})
	if got.Error != nil || strings.Contains(string(got.Answer), secret) || !strings.Contains(string(got.Answer), "the token is") {
		t.Fatalf("echo = %s, %+v; the secret must not leave the process", got.Answer, got.Error)
	}
	if got = ask(t, host, "conduit.nothing", nil); string(got.Answer) != "{}" {
		t.Fatalf("an empty answer = %s", got.Answer)
	}
	for method, want := range map[string]plugins.RequestErrorCode{
		"conduit.limited": plugins.RequestRateLimited, "conduit.broken": plugins.RequestFailed, "conduit.other": plugins.RequestUnknownMethod,
	} {
		if got = ask(t, host, method, nil); got.Error == nil || got.Error.Data.Code != want {
			t.Errorf("%s: %+v, want %s", method, got.Error, want)
		}
	}
}

func TestConduitAnswersAHandfulOfRequestsAtOnce(t *testing.T) {
	release := make(chan struct{})
	var waiting sync.WaitGroup
	waiting.Add(maxAnswering)
	host, _ := startFake(t, fakeOptions{mode: "plugin", answer: func(ctx context.Context, _ plugins.RequestMethod, _ json.RawMessage) (any, error) {
		waiting.Done()
		<-release
		return nil, ctx.Err()
	}})
	answers := make(chan askedByFake, maxAnswering)
	for range maxAnswering {
		go func() { answers <- ask(t, host, "conduit.slow", nil) }()
	}
	waiting.Wait()
	if got := ask(t, host, "conduit.slow", nil); got.Error == nil || got.Error.Data.Code != plugins.RequestRateLimited {
		t.Fatalf("one request too many: %+v", got.Error)
	}
	if err := host.Call(t.Context(), "echo", nil, nil); err != nil {
		t.Fatalf("requests of the plugin block calls to it: %v", err)
	}
	close(release)
	for range maxAnswering {
		if got := <-answers; got.Error != nil {
			t.Fatalf("answer = %+v", got.Error)
		}
	}
}

func TestARequestEndsWithTheProcess(t *testing.T) {
	started, ended := make(chan struct{}), make(chan struct{})
	host, _ := startFake(t, fakeOptions{mode: "plugin", answer: func(ctx context.Context, _ plugins.RequestMethod, _ json.RawMessage) (any, error) {
		close(started)
		<-ctx.Done()
		close(ended)
		return nil, ctx.Err()
	}})
	go func() { _ = host.Call(context.Background(), "ask", map[string]any{"method": "conduit.slow"}, nil) }()
	<-started
	_ = host.Stop(t.Context())
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the request outlived its process")
	}
}

func hostState(host *ProcessHost) plugins.LifecycleState {
	state, _, _, _, _, _, _, _, _ := host.RuntimeStatus()
	return state
}

func TestIdleProcessSleepsAndABusyOneDoesNot(t *testing.T) {
	release, started := make(chan struct{}), make(chan struct{})
	host, _ := startFake(t, fakeOptions{mode: "plugin", answer: func(context.Context, plugins.RequestMethod, json.RawMessage) (any, error) {
		close(started)
		<-release
		return nil, nil
	}})
	if host.StopIdle(t.Context(), time.Hour) {
		t.Fatal("a process that just worked was stopped")
	}
	done := make(chan askedByFake, 1)
	go func() { done <- ask(t, host, "conduit.slow", nil) }()
	<-started
	if host.StopIdle(t.Context(), 0) {
		t.Fatal("a process was stopped in the middle of its work")
	}
	close(release)
	<-done

	if err := host.HandleEvent(t.Context(), plugins.EventMessage{ID: "e1", Kind: plugins.EventCIFailed}); err != nil {
		t.Fatal(err)
	}
	if !host.StopIdle(t.Context(), 0) || hostState(host) != plugins.StateSleeping {
		t.Fatalf("an idle process is %s", hostState(host))
	}
	err := host.Call(t.Context(), "echo", nil, nil)
	if !errors.Is(err, plugins.ErrCallNotSent) {
		t.Fatalf("a call to a sleeping process: %v", err)
	}
	if err := host.Resume(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := host.Call(t.Context(), "echo", nil, nil); err != nil || hostState(host) != plugins.StateRunning {
		t.Fatalf("after waking: %s, %v", hostState(host), err)
	}
}

// slowLauncher starts processes that end only when the test lets them, and
// remembers whether two ran at once.
type slowLauncher struct {
	process.ExecLauncher
	leaving chan struct{}
	release chan struct{}
	running atomic.Int32
	overlap atomic.Bool
}

type slowProcess struct {
	process.Process
	launcher *slowLauncher
	once     sync.Once
}

func (l *slowLauncher) Start(spec process.Spec) (process.Process, error) {
	proc, err := l.ExecLauncher.Start(spec)
	if err == nil && l.running.Add(1) > 1 {
		l.overlap.Store(true)
	}
	return &slowProcess{Process: proc, launcher: l}, err
}

func (p *slowProcess) Interrupt() error {
	p.once.Do(func() {
		p.launcher.leaving <- struct{}{}
		<-p.launcher.release
		p.launcher.running.Add(-1)
	})
	return p.Process.Interrupt()
}

func TestAProcessStartsOnlyAfterTheOlderOneIsGone(t *testing.T) {
	launcher := &slowLauncher{leaving: make(chan struct{}, 10), release: make(chan struct{})}
	newHost := func(previous *ProcessHost) *ProcessHost {
		host := NewProcessHost(plugins.Manifest{ID: "test.fake", Name: "Fake", Backend: &plugins.BackendLayerSpec{
			Transport: plugins.TransportStdioJSONRPC, Command: os.Args[0], Args: []string{"-test.run=^TestHelperFakePlugin$"},
		}}, HostOptions{
			Launcher: launcher, MayStart: func(context.Context) error { return nil }, Previous: previous,
			ExtraEnv: []string{fakeModeEnv + "=plugin"},
		})
		t.Cleanup(func() { _ = host.Stop(context.Background()) })
		return host
	}
	first := newHost(nil)
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	go first.StopIdle(context.Background(), 0)
	<-launcher.leaving

	// The same host wakes, and then a host with newer files takes its place.
	started := make(chan error, 1)
	go func() { started <- first.Resume(t.Context()) }()
	select {
	case err := <-started:
		t.Fatalf("it did not wait for the older process: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	launcher.release <- struct{}{}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	second := newHost(first)
	go func() { started <- second.Resume(t.Context()) }()
	<-launcher.leaving
	launcher.release <- struct{}{}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if hostState(first) != plugins.StateStopped || hostState(second) != plugins.StateRunning || launcher.overlap.Load() {
		t.Fatalf("first %s, second %s, two at once: %v", hostState(first), hostState(second), launcher.overlap.Load())
	}
	close(launcher.release)
}

func TestOnlyAProcessThatRunsForAWhileForgetsItsCrashes(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin"})
	if err := host.AutoRestart(t.Context()); err != nil {
		t.Fatal(err)
	}
	host.Proved()
	if got := host.AutoRestartCount(); got != 1 {
		t.Fatalf("%d restarts right after the start", got)
	}
	host.now = func() time.Time { return time.Now().Add(provedAfter) }
	host.Proved()
	if got := host.AutoRestartCount(); got != 0 {
		t.Fatalf("%d restarts after a while", got)
	}
}

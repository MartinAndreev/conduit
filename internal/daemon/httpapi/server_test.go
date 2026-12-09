package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	"github.com/MartinAndreev/conduit/internal/app/startup"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	projectdomain "github.com/MartinAndreev/conduit/internal/projects"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
	"github.com/coder/websocket"
)

type realLocker struct{ paths lock.Paths }

func (l realLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

type fakeStartup struct {
	delay time.Duration
}

func (f fakeStartup) Initialize(ctx context.Context, _ *startup.Progress) startup.Outcome {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return startup.Outcome{
				Snapshot: startup.Snapshot{OperationID: "startup-test-cancel", Revision: 2, Status: startup.Cancelled},
				Err:      ctx.Err(),
			}
		}
	}
	return startup.Outcome{
		Snapshot: startup.Snapshot{
			OperationID: "startup-test-1",
			Revision:    2,
			Status:      startup.Ready,
		},
	}
}

func shortHomeDir(t *testing.T, prefix string) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, prefix)
	if err != nil {
		dir, err = os.MkdirTemp("", prefix)
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func startTestDaemon(t *testing.T, opts httpapi.Options, busOpts eventbus.Options) (*appdaemon.Service, lock.Paths, domain.RuntimeInfo) {
	t.Helper()
	return startTestDaemonWithStartup(t, fakeStartup{delay: 15 * time.Millisecond}, opts, busOpts)
}

func startTestDaemonWithStartup(t *testing.T, init appdaemon.StartupInitializer, opts httpapi.Options, busOpts eventbus.Options) (*appdaemon.Service, lock.Paths, domain.RuntimeInfo) {
	t.Helper()
	homeDir := shortHomeDir(t, "cnd-a-*")

	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	catalogPath, err := projectinfra.ResolveCatalogPath(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolveCatalogPath: %v", err)
	}

	projSvc := projects.Service{
		Repository:  catalog.Store{Path: catalogPath},
		Directories: projectinfra.Directories{},
	}

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:          realLocker{paths: paths},
		Startup:         init,
		Projects:        projSvc,
		ShutdownTimeout: 2 * time.Second,
		BusOptions:      busOpts,
	})
	if err != nil {
		t.Fatalf("appdaemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, opts)
	info, err := svc.Start(context.Background(), srv)
	if err != nil {
		t.Fatalf("svc.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = svc.Shutdown(context.Background())
	})
	return svc, paths, info
}

func TestLoopbackListenAddressValidation(t *testing.T) {
	homeDir := shortHomeDir(t, "cnd-lb-*")
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	for _, badAddr := range []string{"0.0.0.0:0", ":8080", "192.168.1.5:8080"} {
		svc, err := appdaemon.New(appdaemon.Config{
			Locker:     realLocker{paths: paths},
			ListenAddr: badAddr,
		})
		if err != nil {
			t.Fatalf("appdaemon.New: %v", err)
		}
		srv := httpapi.NewServer(svc, httpapi.Options{})
		if _, err := svc.Start(context.Background(), srv); err == nil {
			_ = svc.Shutdown(context.Background())
			t.Fatalf("expected Start to reject non-loopback listen address %q", badAddr)
		}
	}
}

func TestAuthBearerAndSingleUseWSTickets(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		var cur time.Time
		_ = lockscope.WithMutexLock(&mu, func() error { cur = now; return nil })
		return cur
	}
	advance := func(d time.Duration) {
		_ = lockscope.WithMutexLock(&mu, func() error { now = now.Add(d); return nil })
	}

	_, _, info := startTestDaemon(t, httpapi.Options{
		TicketTTL: 30 * time.Second,
		Now:       nowFn,
	}, eventbus.Options{})

	// 1. Unauthenticated HTTP request -> 401.
	badInfo := info
	badInfo.AuthToken = "wrong-token"
	badClient, err := client.New(badInfo, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New bad: %v", err)
	}
	defer badClient.Close()

	_, err = badClient.Health(context.Background())
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong bearer token, got %v", err)
	}

	// 2. Missing auth on WS upgrade -> 401 before upgrade.
	noAuth := info
	noAuth.AuthToken = ""
	noAuthClient, err := client.New(noAuth, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New noAuth: %v", err)
	}
	defer noAuthClient.Close()
	if _, err := noAuthClient.SubscribeEvents(context.Background(), client.SubscribeOptions{}); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated WS, got %v", err)
	}

	// 3. Single-use ticket succeeds once and fails on reuse.
	goodClient, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New good: %v", err)
	}
	defer goodClient.Close()

	ticket, err := goodClient.IssueWSTicket(context.Background())
	if err != nil {
		t.Fatalf("IssueWSTicket: %v", err)
	}
	stream, err := goodClient.SubscribeEvents(context.Background(), client.SubscribeOptions{ExplicitTicket: ticket.Ticket})
	if err != nil {
		t.Fatalf("first SubscribeEvents with ticket failed: %v", err)
	}
	_ = stream.Close()

	if _, err := goodClient.SubscribeEvents(context.Background(), client.SubscribeOptions{ExplicitTicket: ticket.Ticket}); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused WS ticket, got %v", err)
	}

	// 4. Expired ticket is rejected.
	expTicket, err := goodClient.IssueWSTicket(context.Background())
	if err != nil {
		t.Fatalf("IssueWSTicket expired: %v", err)
	}
	advance(31 * time.Second)
	if _, err := goodClient.SubscribeEvents(context.Background(), client.SubscribeOptions{ExplicitTicket: expTicket.Ticket}); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on expired WS ticket, got %v", err)
	}
}

func TestUDSAndLoopbackParityAndUnavailableProjectWireDTO(t *testing.T) {
	svc, paths, info := startTestDaemon(t, httpapi.Options{}, eventbus.Options{})

	transports := []struct {
		name      string
		preferUDS bool
	}{
		{"loopback_tcp", false},
	}
	if runtime.GOOS != "windows" {
		if info.UnixSocket == "" {
			t.Fatalf("expected non-empty UnixSocket on %s", runtime.GOOS)
		}
		st, err := os.Stat(info.UnixSocket)
		if err != nil {
			t.Fatalf("stat unix socket: %v", err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("unix socket mode = %o, want 0600", st.Mode().Perm())
		}
		transports = append(transports, struct {
			name      string
			preferUDS bool
		}{"unix_socket", true})
	}

	projectDir := t.TempDir()
	for _, tr := range transports {
		t.Run(tr.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			c, err := client.Discover(ctx, paths.DescriptorFile, client.Options{PreferUnixSocket: tr.preferUDS})
			if err != nil {
				t.Fatalf("Discover: %v", err)
			}
			defer c.Close()

			health, err := c.Health(ctx)
			if err != nil {
				t.Fatalf("Health: %v", err)
			}
			if health.InstanceID != info.InstanceID || health.State != domain.StateRunning {
				t.Fatalf("unexpected health: %+v", health)
			}

			// Verify WS + Ticket parity on this transport too.
			stream, err := c.SubscribeEvents(ctx, client.SubscribeOptions{UseTicket: true})
			if err != nil {
				t.Fatalf("SubscribeEvents: %v", err)
			}
			hello, err := stream.Next(ctx)
			if err != nil || hello.Kind != domain.KindStreamHello {
				t.Fatalf("expected hello over %s, got %+v err=%v", tr.name, hello, err)
			}
			_, _ = stream.Next(ctx) // replay_end
			if _, err := svc.Bus().Publish("parity.ping", map[string]string{"transport": tr.name}); err != nil {
				t.Fatalf("Publish: %v", err)
			}
			ping, err := stream.Next(ctx)
			if err != nil || ping.Kind != "parity.ping" {
				t.Fatalf("expected parity.ping over %s, got %+v err=%v", tr.name, ping, err)
			}
			_ = stream.Close()

			reg, err := c.RegisterProject(ctx, projectDir, filepath.Dir(projectDir))
			if err != nil {
				t.Fatalf("RegisterProject: %v", err)
			}
			if !reg.Persisted || reg.Project.ID == "" {
				t.Fatalf("unexpected registration outcome: %+v", reg)
			}

			opened, err := c.RecordOpenedProject(ctx, projectdomain.TUI, reg.Project.ID)
			if err != nil || !opened.Persisted {
				t.Fatalf("RecordOpenedProject: outcome=%+v err=%v", opened, err)
			}

			restored, err := c.RestoreLastProject(ctx, projectdomain.TUI)
			if err != nil || restored.Kind != string(projects.RestoreReady) || restored.Project.ID != reg.Project.ID {
				t.Fatalf("RestoreLastProject: outcome=%+v err=%v", restored, err)
			}

			cat, err := c.ReadCatalog(ctx)
			if err != nil || len(cat.Entries) != 1 {
				t.Fatalf("ReadCatalog: cat=%+v err=%v", cat, err)
			}
		})
	}

	// Delete the registered project directory and verify DirectoryDTO.Cause
	// round-trips cleanly over JSON instead of failing error interface unmarshaling.
	if err := os.RemoveAll(projectDir); err != nil {
		t.Fatalf("remove projectDir: %v", err)
	}
	c, err := client.Discover(context.Background(), paths.DescriptorFile, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	defer c.Close()

	cat, err := c.ReadCatalog(context.Background())
	if err != nil {
		t.Fatalf("ReadCatalog with missing project directory failed JSON decode: %v", err)
	}
	if len(cat.Entries) != 1 || cat.Entries[0].Directory.Kind != projectdomain.Missing || cat.Entries[0].Directory.Cause == "" {
		t.Fatalf("expected missing entry with diagnostic cause, got %+v", cat.Entries)
	}
}

func TestStartupEndpointsAndLiveEvents(t *testing.T) {
	_, _, info := startTestDaemonWithStartup(t, fakeStartup{delay: 120 * time.Millisecond}, httpapi.Options{}, eventbus.Options{})

	c, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := c.SubscribeEvents(ctx, client.SubscribeOptions{})
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	defer stream.Close()
	_, _ = stream.Next(ctx) // hello
	_, _ = stream.Next(ctx) // replay_end

	started, err := c.StartStartup(ctx)
	if err != nil || !started.Active {
		t.Fatalf("StartStartup = %+v err=%v", started, err)
	}

	// Second concurrent start returns 409 Conflict.
	_, err = c.StartStartup(ctx)
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on busy startup, got %v", err)
	}

	// Cancel running startup and confirm terminal startup.updated arrives on WS.
	if _, err := c.CancelStartup(ctx); err != nil {
		t.Fatalf("CancelStartup: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	var sawCancelled bool
	for time.Now().Before(deadline) {
		env, err := stream.Next(ctx)
		if err != nil {
			t.Fatalf("stream.Next: %v", err)
		}
		if env.Kind != domain.KindStartupUpdated {
			continue
		}
		var st domain.StartupState
		if err := json.Unmarshal(env.Payload, &st); err != nil {
			t.Fatalf("unmarshal startup.updated: %v", err)
		}
		if !st.Active && st.Snapshot.Status == string(startup.Cancelled) {
			sawCancelled = true
			break
		}
	}
	if !sawCancelled {
		t.Fatalf("did not receive cancelled startup.updated event over WS")
	}

	// Subsequent GET /api/v1/startup reflects cancelled non-active state.
	st, err := c.StartupState(ctx)
	if err != nil || st.Active || st.Snapshot.Status != string(startup.Cancelled) {
		t.Fatalf("StartupState = %+v err=%v", st, err)
	}
}

func TestWSReconnectDeliversMissedApprovalCardsWithoutLoss(t *testing.T) {
	svc, _, info := startTestDaemon(t, httpapi.Options{}, eventbus.Options{BufferCapacity: 64})

	c, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Connect initially with ticket auth (browser/Wails flow).
	stream1, err := c.SubscribeEvents(ctx, client.SubscribeOptions{UseTicket: true})
	if err != nil {
		t.Fatalf("SubscribeEvents #1: %v", err)
	}

	hello1, err := stream1.Next(ctx)
	if err != nil || hello1.Kind != domain.KindStreamHello {
		t.Fatalf("expected stream.hello, got %+v err=%v", hello1, err)
	}
	replayEnd1, err := stream1.Next(ctx)
	if err != nil || replayEnd1.Kind != domain.KindStreamReplayEnd {
		t.Fatalf("expected stream.replay_end, got %+v err=%v", replayEnd1, err)
	}

	// Publish first event while connected.
	firstEnv, err := svc.Bus().Publish("approval.requested", map[string]string{"approval_id": "apr-1"})
	if err != nil {
		t.Fatalf("Publish apr-1: %v", err)
	}
	got1, err := stream1.Next(ctx)
	if err != nil || got1.Cursor != firstEnv.Cursor || got1.Kind != "approval.requested" {
		t.Fatalf("stream1 first event = %+v, err=%v", got1, err)
	}

	// Client disconnects.
	_ = stream1.Close()

	// While disconnected, daemon emits approval cards that MUST NOT be lost on reconnect.
	env2, _ := svc.Bus().Publish("approval.requested", map[string]string{"approval_id": "apr-2"})
	env3, _ := svc.Bus().Publish("approval.requested", map[string]string{"approval_id": "apr-3"})
	env4, _ := svc.Bus().Publish("approval.resolved", map[string]string{"approval_id": "apr-1"})

	// Reconnect from last observed cursor using a fresh WS ticket.
	stream2, err := c.SubscribeEvents(ctx, client.SubscribeOptions{
		AfterCursor: got1.Cursor,
		InstanceID:  info.InstanceID,
		UseTicket:   true,
	})
	if err != nil {
		t.Fatalf("SubscribeEvents #2: %v", err)
	}
	defer stream2.Close()

	hello2, err := stream2.Next(ctx)
	if err != nil || hello2.Kind != domain.KindStreamHello {
		t.Fatalf("expected stream.hello #2, got %+v err=%v", hello2, err)
	}

	wantMissed := []domain.Envelope{env2, env3, env4}
	for i, want := range wantMissed {
		got, err := stream2.Next(ctx)
		if err != nil {
			t.Fatalf("replay[%d] err: %v", i, err)
		}
		if got.Cursor != want.Cursor || got.Kind != want.Kind || got.EventID != want.EventID {
			t.Fatalf("replay[%d] = %+v, want cursor=%d kind=%s id=%s", i, got, want.Cursor, want.Kind, want.EventID)
		}
	}

	replayEnd2, err := stream2.Next(ctx)
	if err != nil || replayEnd2.Kind != domain.KindStreamReplayEnd {
		t.Fatalf("expected stream.replay_end #2, got %+v err=%v", replayEnd2, err)
	}

	// Live events continue seamlessly after replay_end.
	env5, _ := svc.Bus().Publish("approval.resolved", map[string]string{"approval_id": "apr-2"})
	got5, err := stream2.Next(ctx)
	if err != nil || got5.Cursor != env5.Cursor || got5.Kind != "approval.resolved" {
		t.Fatalf("live event after replay = %+v, err=%v", got5, err)
	}

	// Reconnecting with a stale daemon instance_id triggers stream.resync_required.
	stream3, err := c.SubscribeEvents(ctx, client.SubscribeOptions{
		AfterCursor: 2,
		InstanceID:  "daemon-previous-incarnation",
	})
	if err != nil {
		t.Fatalf("SubscribeEvents #3: %v", err)
	}
	defer stream3.Close()

	_, err = stream3.Next(ctx) // stream.hello
	if err != nil {
		t.Fatalf("stream3 hello: %v", err)
	}
	resyncEnv, err := stream3.Next(ctx)
	if err != nil || resyncEnv.Kind != domain.KindStreamResyncRequired {
		t.Fatalf("expected stream.resync_required, got %+v err=%v", resyncEnv, err)
	}
	var payload domain.ResyncRequiredPayload
	if err := json.Unmarshal(resyncEnv.Payload, &payload); err != nil {
		t.Fatalf("unmarshal resync payload: %v", err)
	}
	if payload.Reason != "instance_changed" || payload.HeadCursor != env5.Cursor {
		t.Fatalf("unexpected resync payload: %+v", payload)
	}
}

func TestShutdownEndpointDeliversShuttingDownAndGoingAwayToWS(t *testing.T) {
	svc, paths, info := startTestDaemon(t, httpapi.Options{}, eventbus.Options{})

	c, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream, err := c.SubscribeEvents(ctx, client.SubscribeOptions{})
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	defer stream.Close()
	_, _ = stream.Next(ctx) // hello
	_, _ = stream.Next(ctx) // replay_end

	if err := c.Shutdown(ctx); err != nil {
		t.Fatalf("POST /api/v1/shutdown: %v", err)
	}

	// Active WS client must receive daemon.shutting_down followed by StatusGoingAway.
	shutdownEnv, err := stream.Next(ctx)
	if err != nil || shutdownEnv.Kind != domain.KindDaemonShuttingDown {
		t.Fatalf("expected daemon.shutting_down envelope, got %+v err=%v", shutdownEnv, err)
	}
	_, closeErr := stream.Next(ctx)
	if websocket.CloseStatus(closeErr) != websocket.StatusGoingAway {
		t.Fatalf("expected StatusGoingAway close frame, got status=%v err=%v", websocket.CloseStatus(closeErr), closeErr)
	}

	select {
	case <-svc.Done():
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon did not finish shutting down")
	}

	if _, err := lock.ReadDescriptor(context.Background(), paths.DescriptorFile); !errors.Is(err, domain.ErrDescriptorNotFound) {
		t.Fatalf("expected daemon.json to be removed on shutdown; err = %v", err)
	}
}

func TestDeadWSPeerTerminatedOnPingFailure(t *testing.T) {
	_, _, info := startTestDaemon(t, httpapi.Options{
		PingInterval: 30 * time.Millisecond,
		WriteTimeout: 40 * time.Millisecond,
	}, eventbus.Options{})

	c, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Connect and consume initial frames, then stop reading so the client never
	// answers server pings while the event bus remains completely idle.
	stream, err := c.SubscribeEvents(ctx, client.SubscribeOptions{})
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	defer stream.Close()
	_, _ = stream.Next(ctx) // hello
	_, _ = stream.Next(ctx) // replay_end

	// Wait longer than PingInterval + WriteTimeout so server ping fails and tears down connection.
	time.Sleep(180 * time.Millisecond)

	// Next read must observe connection closure promptly instead of hanging on an idle bus.
	readCtx, readCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer readCancel()
	if _, err := stream.Next(readCtx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected server to close dead WS peer after ping timeout, got err=%v", err)
	}
}

func TestConcurrentShutdownAndInFlightWSUpgrades(t *testing.T) {
	svc, _, info := startTestDaemon(t, httpapi.Options{}, eventbus.Options{})

	c, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			stream, err := c.SubscribeEvents(ctx, client.SubscribeOptions{})
			if err == nil {
				_ = stream.Close()
			}
		}()
	}

	close(start)
	report := svc.Shutdown(context.Background())
	wg.Wait()

	if !report.Complete || report.Err != nil {
		t.Fatalf("expected clean shutdown under concurrent WS upgrades, got %+v", report)
	}
}

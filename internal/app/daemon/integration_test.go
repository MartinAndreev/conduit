package daemon_test

import (
	"context"
	"io"
	"os"
	"runtime"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/eventbus"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/process"
)

type realDirLocker struct{ paths lock.Paths }

func (l realDirLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

func TestGracefulShutdownReapsOwnedChildProcessUnderRace(t *testing.T) {
	if os.Getenv("CONDUIT_TEST_SLEEP_CHILD") == "1" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}

	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	homeDir, err := os.MkdirTemp(base, "cnd-e2e-*")
	if err != nil {
		homeDir, err = os.MkdirTemp("", "cnd-e2e-*")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeDir) })

	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:          realDirLocker{paths: paths},
		ShutdownTimeout: 3 * time.Second,
		BusOptions:      eventbus.Options{},
	})
	if err != nil {
		t.Fatalf("appdaemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(context.Background(), srv)
	if err != nil {
		t.Fatalf("svc.Start: %v", err)
	}

	// Launch a real long-running OS child process and register its CleanupOwner.
	child, err := (process.ExecLauncher{}).Start(process.Spec{
		Path: os.Args[0],
		Args: []string{"-test.run=^TestGracefulShutdownReapsOwnedChildProcessUnderRace$"},
		Env:  []string{"CONDUIT_TEST_SLEEP_CHILD=1"},
	})
	if err != nil {
		_ = svc.Shutdown(context.Background())
		t.Fatalf("Start child process: %v", err)
	}
	drainDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, child.Stdout())
		_, _ = io.Copy(io.Discard, child.Stderr())
		close(drainDone)
	}()
	owner := process.NewCleanupOwnerWithDrain(child, drainDone)
	svc.Processes().Register("test-child", appdaemon.NewProcessCleanup(owner))

	// Connect an active WS client simultaneously to exercise full teardown under -race.
	c, err := client.New(info, client.Options{PreferUnixSocket: true})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	defer c.Close()

	streamCtx, streamCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer streamCancel()
	stream, err := c.SubscribeEvents(streamCtx, client.SubscribeOptions{})
	if err != nil {
		t.Fatalf("SubscribeEvents: %v", err)
	}
	defer stream.Close()
	_, _ = stream.Next(streamCtx) // stream.hello
	_, _ = stream.Next(streamCtx) // stream.replay_end

	report := svc.Shutdown(context.Background())
	if !report.Complete || report.Err != nil {
		t.Fatalf("expected clean bounded shutdown with real child process, got report=%+v", report)
	}
	if !owner.Latest().RootReaped || !owner.Latest().Complete {
		t.Fatalf("expected child process to be reaped and cleaned up, state=%+v", owner.Latest())
	}
}

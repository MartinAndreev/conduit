package daemon_test

import (
	"context"
	"os"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type testLocker struct{ paths lock.Paths }

func (l testLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

func TestDaemonShutdownDrainsOwnedMCPRuntimeAndCleansSockets(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-d-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	mcpRT, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   paths.DataDir,
		Transport: transport.Adapter{},
		Registry:  mcptools.NewRegistry(mcptools.Ports{}),
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:          testLocker{paths: paths},
		MCPRuntime:      mcpRT,
		ListenAddr:      "127.0.0.1:0",
		ShutdownTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("appdaemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	if _, err := svc.Start(ctx, srv); err != nil {
		t.Fatalf("svc.Start: %v", err)
	}

	lease, err := mcpRT.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:     "@coder",
		Role:      domainmcp.RoleCoder,
		ScopeKind: domainmcp.ScopeProjectThread,
		ProjectID: "proj-daemon",
		ThreadID:  "thread-daemon",
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	sockPath := lease.SocketPath()
	sessDir := lease.SessionDir()

	report := svc.Shutdown(ctx)
	if !report.Complete {
		t.Fatalf("daemon shutdown incomplete: %+v", report)
	}
	if _, err := os.Lstat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("daemon shutdown did not remove MCP socket: %v", err)
	}
	if _, err := os.Lstat(sessDir); !os.IsNotExist(err) {
		t.Fatalf("daemon shutdown did not remove MCP session dir: %v", err)
	}
}

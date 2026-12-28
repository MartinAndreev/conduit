//go:build !windows

package mcp_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	"github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/bridge"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type memoryEventAppender struct {
	mu     sync.Mutex
	events []events.Event
}

func (a *memoryEventAppender) Append(_ context.Context, ev events.Event) (events.Event, error) {
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		a.events = append(a.events, ev)
		return nil
	})
	return ev, nil
}

func (a *memoryEventAppender) Snapshot() []events.Event {
	var out []events.Event
	_ = lockscope.WithMutexLock(&a.mu, func() error {
		out = append([]events.Event(nil), a.events...)
		return nil
	})
	return out
}

func dialAuthenticated(t *testing.T, sockPath, token string) net.Conn {
	t.Helper()
	conn, err := transport.DialSession(sockPath, time.Second)
	if err != nil {
		t.Fatalf("DialSession: %v", err)
	}
	resp, err := transport.SendAuthHandshake(conn, token, time.Second)
	if err != nil || !resp.OK {
		_ = conn.Close()
		t.Fatalf("SendAuthHandshake failed: resp=%+v err=%v", resp, err)
	}
	return conn
}

func rpcRoundTrip(t *testing.T, conn net.Conn, r *bufio.Reader, line string) map[string]any {
	t.Helper()
	if _, err := io.WriteString(conn, line+"\n"); err != nil {
		t.Fatalf("write rpc: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	respLine, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read rpc: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(respLine, &out); err != nil {
		t.Fatalf("decode rpc %q: %v", string(respLine), err)
	}
	return out
}

func TestRuntimeEndToEndBridgePolicyAuditAndRevoke(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "proj.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	defer store.Close()

	pSvc := projectsvc.Service{Todos: store.Todos(), Handovers: store.Handovers(), Notes: store.Notes(), Verifications: store.Verifications()}
	reg := tools.NewRegistry(tools.Ports{
		NoteStore:         store.Notes(),
		TodoStore:         store.Todos(),
		HandoverStore:     store.Handovers(),
		VerificationStore: store.Verifications(),
		ProjectWriter:     pSvc,
	})
	journal := &memoryEventAppender{}

	rt, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   dataDir,
		Transport: transport.Adapter{},
		Registry:  reg,
		Events:    journal,
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown(context.Background())

	handle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:             "@coder",
		Role:              domain.RoleCoder,
		ScopeKind:         domain.ScopeProjectThread,
		ProjectID:         "proj-a",
		ThreadID:          "thread-1",
		RunID:             "run-1",
		SessionID:         "sess-1",
		RequireActiveTurn: true,
		RequireHarnessPID: true,
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	// Attach our own PID as harness root PID so kernel peer-PID ancestry succeeds.
	handle.AttachHarnessPID(os.Getpid())

	// Run real bridge in-process over pipes.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	bridgeDone := make(chan error, 1)
	go func() {
		bridgeDone <- bridge.Run(context.Background(), bridge.Config{
			SocketPath: handle.SocketPath(),
			OwnerPID:   handle.OwnerPID(),
			TokenEnv:   bridge.DefaultTokenEnv,
			Stdin:      inR,
			Stdout:     outW,
			LookupEnv:  func(string) (string, bool) { return handle.Token(), true },
			Unsetenv:   func(string) error { return nil },
		})
		_ = outW.Close()
	}()

	br := bufio.NewReader(outR)
	send := func(req string) map[string]any {
		_, err := io.WriteString(inW, req+"\n")
		if err != nil {
			t.Fatalf("write bridge stdin: %v", err)
		}
		line, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read bridge stdout: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("decode bridge stdout %q: %v", string(line), err)
		}
		return m
	}

	// 1. Initialize + tools/list (must hide unconfigured conduit_ask_bot / conduit_request_approval).
	initResp := send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if initResp["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("unexpected protocolVersion: %v", initResp)
	}
	listResp := send(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	listed := listResp["result"].(map[string]any)["tools"].([]any)
	names := make(map[string]bool)
	for _, item := range listed {
		names[item.(map[string]any)["name"].(string)] = true
	}
	if !names["conduit_notes_write"] || !names["conduit_update_todo"] || !names["conduit_append_handover"] {
		t.Fatalf("missing expected coder tools: %v", names)
	}
	if names["conduit_ask_bot"] || names["conduit_request_approval"] || names["conduit_pr_merge"] {
		t.Fatalf("unconfigured or forbidden tools must be hidden: %v", names)
	}

	// 2. Call before BindTurn -> turn_inactive (-32007).
	preBind := send(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"conduit_read_todo","arguments":{}}}`)
	if int(preBind["error"].(map[string]any)["code"].(float64)) != domain.CodeTurnInactive {
		t.Fatalf("expected CodeTurnInactive before BindTurn, got %v", preBind)
	}

	// 3. Pre-dispatch BindTurn(intentID) -> allowed immediately!
	handle.BindTurn("intent-1")
	createResp := send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"conduit_update_todo","arguments":{"action":"create","title":"Ship MCP with lin_api_secret12345678901234567890"}}}`)
	if createResp["error"] != nil {
		t.Fatalf("expected create todo to succeed, got %v", createResp)
	}

	// 4. Cross-project call -> CodeCrossProjectDenied (-32004).
	crossResp := send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"conduit_read_todo","arguments":{"project_id":"proj-b"}}}`)
	if int(crossResp["error"].(map[string]any)["code"].(float64)) != domain.CodeCrossProjectDenied {
		t.Fatalf("expected CodeCrossProjectDenied, got %v", crossResp)
	}

	// 5. Forbidden PR merge call -> CodeForbiddenTool (-32005).
	mergeResp := send(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"conduit_pr_merge","arguments":{}}}`)
	if int(mergeResp["error"].(map[string]any)["code"].(float64)) != domain.CodeForbiddenTool {
		t.Fatalf("expected CodeForbiddenTool, got %v", mergeResp)
	}

	// 6. Verify durable audit journal redacted the Linear token!
	evs := journal.Snapshot()
	if len(evs) < 4 {
		t.Fatalf("expected at least 4 audit events, got %d", len(evs))
	}
	for _, ev := range evs {
		if strings.Contains(string(ev.Payload), "lin_api_secret") {
			t.Fatalf("audit journal leaked Linear token: %s", string(ev.Payload))
		}
	}

	// 7. RevokeLease -> immediately disconnects bridge and removes socket & session dir!
	sockPath := handle.SocketPath()
	sessDir := handle.SessionDir()
	if err := handle.Revoke("session_closed"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	_ = inW.Close()
	select {
	case <-bridgeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("bridge did not exit after Revoke")
	}
	if _, err := os.Lstat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("socket file still exists after Revoke: %v", err)
	}
	if _, err := os.Lstat(sessDir); !os.IsNotExist(err) {
		t.Fatalf("session dir still exists after Revoke: %v", err)
	}
}

func TestRuntimeRejectsUnauthorizedPeerPID(t *testing.T) {
	ctx := context.Background()
	reg := tools.NewRegistry(tools.Ports{})
	rt, err := appmcp.NewRuntime(appmcp.Config{DataDir: t.TempDir(), Transport: transport.Adapter{}, Registry: reg})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown(context.Background())

	handle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:             "@coder",
		Role:              domain.RoleCoder,
		ScopeKind:         domain.ScopeProjectThread,
		ProjectID:         "proj-a",
		ThreadID:          "thread-1",
		RequireHarnessPID: true,
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	defer handle.Revoke("cleanup")

	// Attach a non-ancestor PID (999999) so our own process is rejected even with valid token!
	handle.AttachHarnessPID(999999)

	conn, err := transport.DialSession(handle.SocketPath(), time.Second)
	if err != nil {
		t.Fatalf("DialSession: %v", err)
	}
	defer conn.Close()

	resp, err := transport.SendAuthHandshake(conn, handle.Token(), time.Second)
	if err != nil {
		t.Fatalf("SendAuthHandshake transport err: %v", err)
	}
	if resp.OK || resp.Code != "peer_denied" {
		t.Fatalf("expected peer_denied for non-descendant PID, got %+v", resp)
	}
}

func TestRuntimeRaceRevokeDuringInFlightCallAndBindUnbind(t *testing.T) {
	ctx := context.Background()
	started := make(chan struct{})
	cancelled := make(chan struct{})

	reg := tools.NewRegistry(tools.Ports{})
	reg.Register(tools.ToolEntry{
		Spec: domain.ToolSpec{
			Name:               "conduit_slow_probe",
			RequiredCapability: domain.CapTodoRead,
			Scope:              domain.ToolScopeThread,
		},
		PortAvailable: func(tools.Ports) bool { return true },
		Execute: func(ctx context.Context, _ tools.Ports, _ domain.SessionLease, _ json.RawMessage) (any, error) {
			select {
			case <-started:
			default:
				close(started)
			}
			<-ctx.Done()
			select {
			case <-cancelled:
			default:
				close(cancelled)
			}
			return nil, ctx.Err()
		},
	})

	rt, err := appmcp.NewRuntime(appmcp.Config{DataDir: t.TempDir(), Transport: transport.Adapter{}, Registry: reg})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown(context.Background())

	handle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:             "@coder",
		Role:              domain.RoleCoder,
		ScopeKind:         domain.ScopeProjectThread,
		ProjectID:         "proj-a",
		ThreadID:          "thread-1",
		RequireActiveTurn: true,
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	handle.BindTurn("intent-race")

	conn := dialAuthenticated(t, handle.SocketPath(), handle.Token())
	defer conn.Close()

	_, _ = io.WriteString(conn, `{"jsonrpc":"2.0","id":77,"method":"tools/call","params":{"name":"conduit_slow_probe","arguments":{}}}`+"\n")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slow tool did not start")
	}

	// Concurrent BindTurn / AttachAdapterTurnID / UnbindTurn stress alongside in-flight call + Revoke.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			handle.BindTurn("intent-race")
			handle.AttachAdapterTurnID("intent-race", "turn-1")
			handle.UnbindTurn("intent-race")
			handle.BindTurn("intent-race")
		}
	}()

	if err := handle.Revoke("cancel_race"); err != nil {
		t.Fatalf("Revoke during in-flight call: %v", err)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("Revoke did not cancel in-flight tool handler")
	}
	wg.Wait()
}

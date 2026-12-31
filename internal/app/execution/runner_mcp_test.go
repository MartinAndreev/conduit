package execution_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	"github.com/MartinAndreev/conduit/internal/events"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/memoryinfra"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type mcpFakeProvider struct {
	t            *testing.T
	gotMCPConfig []provider.MCPServerConfig
	calledEarly  bool
	earlyErr     error
	socketPath   string
	sessionDir   string
}

func (p *mcpFakeProvider) Inspect(context.Context, provider.InspectRequest) (provider.ProviderDescriptor, error) {
	return provider.ProviderDescriptor{ProviderName: "fake-mcp"}, nil
}

func (p *mcpFakeProvider) OpenSession(_ context.Context, req provider.OpenSessionRequest) (provider.OpenSessionResult, error) {
	p.gotMCPConfig = req.MCPServers
	if req.OnProcessStarted != nil {
		req.OnProcessStarted(os.Getpid())
	}
	if len(req.MCPServers) > 0 {
		p.sessionDir = req.MCPServers[0].SessionDir
		for i, arg := range req.MCPServers[0].Args {
			if arg == "--socket" && i+1 < len(req.MCPServers[0].Args) {
				p.socketPath = req.MCPServers[0].Args[i+1]
			}
		}
	}
	return provider.OpenSessionResult{
		Session: &mcpFakeSession{p: p, ref: provider.SessionRef{AdapterSessionID: "adapter-sess-1"}},
	}, nil
}

type mcpFakeSession struct {
	p      *mcpFakeProvider
	ref    provider.SessionRef
	events chan provider.ProviderEvent
}

func (s *mcpFakeSession) Ref() provider.SessionRef { return s.ref }
func (s *mcpFakeSession) Capabilities() provider.CapabilitySnapshot {
	return provider.CapabilitySnapshot{ProviderName: "fake-mcp"}
}
func (s *mcpFakeSession) Events(context.Context, provider.EventCursor) (provider.EventStream, error) {
	s.events = make(chan provider.ProviderEvent, 8)
	return &chanEventStream{ch: s.events}, nil
}
func (s *mcpFakeSession) ObserveState(context.Context, provider.ObserveStateRequest) (provider.SessionSnapshot, error) {
	return provider.SessionSnapshot{}, nil
}
func (s *mcpFakeSession) StartTurn(_ context.Context, req provider.StartTurnRequest) (provider.StartTurnResult, error) {
	// CON-4 H2 check: invoke an MCP tool INSIDE StartTurn before StartTurn has
	// returned an AdapterTurnID — must succeed because Runner bound IntentID pre-dispatch!
	if len(s.p.gotMCPConfig) > 0 && s.p.socketPath != "" {
		tok := s.p.gotMCPConfig[0].Env["CONDUIT_MCP_TOKEN"]
		conn, err := transport.DialSession(s.p.socketPath, time.Second)
		if err != nil {
			s.p.earlyErr = err
		} else {
			defer conn.Close()
			resp, herr := transport.SendAuthHandshake(conn, tok, time.Second)
			if herr != nil || !resp.OK {
				s.p.earlyErr = herr
			} else {
				_, _ = io.WriteString(conn, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"conduit_read_todo","arguments":{}}}`+"\n")
				r := bufio.NewReader(conn)
				line, rerr := r.ReadString('\n')
				if rerr != nil {
					s.p.earlyErr = rerr
				} else if !strings.Contains(line, `"error"`) {
					s.p.calledEarly = true
				} else {
					s.p.earlyErr = io.ErrUnexpectedEOF
				}
			}
		}
	}

	turnRef := provider.TurnRef{AdapterTurnID: "turn-1"}
	s.events <- makeEvent(s.p.t, 1, "turn-1", provider.AssistantTextEvent{
		Phase: provider.AssistantFinal,
		Update: provider.TextSegmentUpdate{
			ItemID: "f1", SegmentID: "text", Text: "done", Mode: provider.UpdateSnapshot, Version: 1,
		},
	})
	s.events <- makeEvent(s.p.t, 2, "turn-1", provider.TurnStateEvent{
		Previous: provider.TurnActive, Current: provider.TurnNativeTerminal, TerminalReason: "completed",
	})
	close(s.events)
	return provider.StartTurnResult{
		Turn:              turnRef,
		Assignment:        req.Assignment,
		TargetingStrength: provider.TargetNativeTurnID,
		ResultEnforcement: provider.SchemaNone,
	}, nil
}
func (s *mcpFakeSession) Steer(context.Context, provider.SteerRequest) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *mcpFakeSession) RespondPermission(context.Context, provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *mcpFakeSession) AnswerQuestion(context.Context, provider.QuestionAnswer) (provider.DeliveryReceipt, error) {
	return provider.DeliveryReceipt{}, nil
}
func (s *mcpFakeSession) InterruptTurn(context.Context, provider.InterruptRequest) (provider.InterruptResult, error) {
	return provider.InterruptResult{}, nil
}
func (s *mcpFakeSession) Close(context.Context, provider.CloseSessionRequest) (provider.CloseSessionResult, error) {
	return provider.CloseSessionResult{HandleClosed: true, ResourcesReleased: true}, nil
}

type chanEventStream struct{ ch chan provider.ProviderEvent }

func (c *chanEventStream) Receive(ctx context.Context) (provider.ProviderEvent, error) {
	select {
	case ev, ok := <-c.ch:
		if !ok {
			return provider.ProviderEvent{}, io.EOF
		}
		return ev, nil
	case <-ctx.Done():
		return provider.ProviderEvent{}, ctx.Err()
	}
}
func (c *chanEventStream) Close() error { return nil }

func TestRunnerRunTurnPreDispatchMCPBindAndRevokeOnClose(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "proj.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	defer store.Close()

	pSvc := projectsvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
	}
	reg := mcptools.NewRegistry(mcptools.Ports{
		NoteStore:         store.Notes(),
		TodoStore:         store.Todos(),
		HandoverStore:     store.Handovers(),
		VerificationStore: store.Verifications(),
		ProjectWriter:     pSvc,
	})
	rt, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   t.TempDir(),
		Transport: transport.Adapter{},
		Registry:  reg,
		Events:    store.Events(),
	})
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Shutdown(context.Background())

	runner := newTestRunner(t, store, memoryinfra.NewWorkspaceSnapshots(nil), now)
	runner.MCPRuntime = rt
	runner.MCPBridgeBinary = testtemp.Abs("/usr/local/bin/conduit")

	fake := &mcpFakeProvider{t: t}
	res, err := runner.RunTurn(ctx, fake, appexec.RunTurnRequest{
		ProjectID:    "proj-runner",
		WorkspaceDir: t.TempDir(),
		Model:        provider.ModelSelection{ModelID: "test-model"},
		Parts:        []provider.InputPart{{Kind: provider.InputInstruction, Text: "hello"}},
		Memory:       appexec.MemoryOptions{Mode: appexec.MemoryModeNone},
		ThreadID:     "thread-runner",
		BotID:        "@coder",
		Role:         domainmcp.RoleCoder,
		EnableMCP:    true,
		RunTimeout:   time.Minute,
	})
	if err != nil {
		t.Fatalf("RunTurn failed: %v", err)
	}
	if len(fake.gotMCPConfig) != 1 {
		t.Fatalf("expected 1 injected MCP server config, got %d", len(fake.gotMCPConfig))
	}
	if fake.earlyErr != nil || !fake.calledEarly {
		t.Fatalf("pre-dispatch MCP tool call during StartTurn failed (H2 regression): called=%v err=%v", fake.calledEarly, fake.earlyErr)
	}
	// After RunTurn completes, the lease must be revoked and socket/session dir cleaned up!
	if _, err := os.Lstat(fake.socketPath); !os.IsNotExist(err) {
		t.Fatalf("MCP socket still exists after RunTurn close: %v", err)
	}
	if _, err := os.Lstat(fake.sessionDir); !os.IsNotExist(err) {
		t.Fatalf("MCP session dir still exists after RunTurn close: %v", err)
	}
	// Confirm audit journal recorded the MCP tool call under RunID.
	evs, err := store.Events().Replay(ctx, events.RunID(res.Assignment.RunID), 0, 50)
	if err != nil {
		t.Fatalf("Replay events: %v", err)
	}
	foundAudit := false
	for _, ev := range evs {
		if ev.Kind == appmcp.EventToolCallCompleted {
			var payload map[string]any
			if json.Unmarshal(ev.Payload, &payload) == nil && payload["ToolName"] == "conduit_read_todo" {
				foundAudit = true
			}
		}
	}
	if !foundAudit {
		t.Fatalf("expected %s audit event in run journal, got %d events", appmcp.EventToolCallCompleted, len(evs))
	}
}

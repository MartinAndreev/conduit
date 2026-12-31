package pm_test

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

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/bridge"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pminfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type mcpTestRoots map[string]string

func (m mcpTestRoots) ResolveProjectRoot(_ context.Context, projectID string) (string, error) {
	if p, ok := m[projectID]; ok {
		return p, nil
	}
	return "", os.ErrNotExist
}

type mcpFakeLinear struct {
	story       plugins.Story
	lastComment string
}

func (f *mcpFakeLinear) ProviderInfo(context.Context) (plugins.ProviderInfo, error) {
	return plugins.ProviderInfo{PluginID: "conduit.linear", ProviderName: "linear", Healthy: true}, nil
}
func (f *mcpFakeLinear) ListStories(context.Context, plugins.StoryFilter) ([]plugins.Story, error) {
	return []plugins.Story{f.story}, nil
}
func (f *mcpFakeLinear) GetStory(context.Context, string) (plugins.Story, error) {
	return f.story, nil
}
func (f *mcpFakeLinear) ListComments(context.Context, string) ([]plugins.StoryComment, error) {
	return nil, nil
}
func (f *mcpFakeLinear) AddComment(_ context.Context, storyID, body string) (plugins.StoryComment, error) {
	f.lastComment = body
	return plugins.StoryComment{ID: "c-1", StoryID: storyID, Author: "Conduit", Body: body, CreatedAt: time.Now().UTC()}, nil
}
func (f *mcpFakeLinear) TransitionStory(_ context.Context, _ string, status string) (plugins.Story, error) {
	f.story.Status = status
	return f.story, nil
}

func openBridgeClient(t *testing.T, handle *appmcp.LeaseHandle) (send func(string) map[string]any, closeFn func()) {
	t.Helper()
	handle.AttachHarnessPID(os.Getpid())
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- bridge.Run(context.Background(), bridge.Config{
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
	send = func(req string) map[string]any {
		t.Helper()
		if _, err := io.WriteString(inW, req+"\n"); err != nil {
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
	_ = send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	closeFn = func() {
		_ = inW.Close()
		<-done
		_ = handle.Revoke("test_done")
	}
	return send, closeFn
}

func TestMCPAssistantPMReadAndApprovalGatedWrite(t *testing.T) {
	ctx := context.Background()
	tmpDir, err := os.MkdirTemp(testtemp.Root(), "cnd-pm-mcp-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	repo := filepath.Join(tmpDir, "repo")
	specDir := filepath.Join(repo, "specs", "020-pm")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte("# 020 PM\n\nMCP test spec.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(specDir, "tasks.md"), []byte("- [x] Read\n- [ ] Approve\n"), 0o644)

	store, err := turso.Open(ctx, filepath.Join(tmpDir, "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	plugSvc := appplugins.NewService(appplugins.Config{})
	linearFake := &mcpFakeLinear{
		story: plugins.Story{
			ID:         "uuid-18",
			Key:        "CON-18",
			Title:      "Official PM plugins",
			Status:     "In Progress",
			StatusKind: "in_progress",
		},
	}
	plugSvc.RegisterBuiltinPM("conduit.linear", linearFake)
	plugSvc.RegisterBuiltinPM("conduit.speckit", pminfra.NewSpecKitProvider(pminfra.SpecKitOptions{}))

	pmSvc := apppm.NewService(apppm.Config{
		Projects: mcpTestRoots{"proj-1": repo},
		Plugins:  plugSvc,
	})

	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register(domainmcp.ToolPMUpdate, pmSvc.PMUpdateApprovalExecutor())
	approvalsSvc := &appapprovals.Service{
		Store:    store.Approvals(),
		Executor: execReg,
	}

	rt, err := appmcp.NewRuntime(appmcp.Config{
		DataDir:   tmpDir,
		Transport: transport.Adapter{},
		Registry: mcptools.NewRegistry(mcptools.Ports{
			ApprovalGate: approvalsSvc,
			PM:           pmSvc,
		}),
	})
	if err != nil {
		t.Fatalf("new mcp runtime: %v", err)
	}
	defer func() { _ = rt.Shutdown(context.Background()) }()

	asstHandle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:      "assistant",
		Role:       domainmcp.RoleAssistant,
		ScopeKind:  domainmcp.ScopeProjectThread,
		ProjectID:  "proj-1",
		ThreadID:   "th-1",
		RunID:      "run-1",
		SessionID:  "sess-1",
		RunTimeout: time.Minute,
	})
	if err != nil {
		t.Fatalf("open assistant lease: %v", err)
	}
	sendAsst, closeAsst := openBridgeClient(t, asstHandle)
	defer closeAsst()

	// 1. Read Spec Kit stories immediately via conduit_pm_list_stories.
	listResp := sendAsst(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"conduit_pm_list_stories","arguments":{"provider":"speckit"}}}`)
	if listResp["error"] != nil {
		t.Fatalf("expected speckit read to succeed, got %+v", listResp)
	}
	rawList, _ := json.Marshal(listResp)
	if !strings.Contains(string(rawList), "SPEC-020") {
		t.Fatalf("expected SPEC-020 in MCP read result, got %s", string(rawList))
	}

	// 2. Call conduit_pm_update -> MUST queue pending approval, NOT mutate linearFake directly!
	updResp := sendAsst(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"conduit_pm_update","arguments":{"provider":"linear","issue_id":"CON-18","action":"comment","comment":"Completed contract tests","rationale":"Notify owner in Linear"}}}`)
	if updResp["error"] != nil {
		t.Fatalf("expected approval pending result, got %+v", updResp)
	}
	if linearFake.lastComment != "" {
		t.Fatalf("conduit_pm_update executed WITHOUT human approval! lastComment=%q", linearFake.lastComment)
	}

	// 3. Approve the queued card as human -> executes comment on Linear!
	pending, err := approvalsSvc.ListApprovals(ctx, domainapprovals.ApprovalFilter{ProjectID: "proj-1"})
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected 1 pending approval, got err=%v count=%d", err, len(pending))
	}
	resolved, err := approvalsSvc.Approve(ctx, appapprovals.ApproveRequest{
		ApprovalID:          pending[0].ID,
		ActorID:             "human",
		ExpectedBindingHash: pending[0].BindingHash,
	})
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if resolved.Card.Status != domainapprovals.StatusExecuted {
		t.Fatalf("expected executed approval card, got %+v", resolved.Card)
	}
	if linearFake.lastComment != "Completed contract tests" {
		t.Fatalf("expected comment executed after approval, got %q", linearFake.lastComment)
	}

	// 4. Non-assistant role (@coder) must be denied conduit_pm_update.
	coderHandle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:      "coder",
		Role:       domainmcp.RoleCoder,
		ScopeKind:  domainmcp.ScopeProjectThread,
		ProjectID:  "proj-1",
		ThreadID:   "th-1",
		RunID:      "run-2",
		SessionID:  "sess-2",
		RunTimeout: time.Minute,
	})
	if err != nil {
		t.Fatalf("open coder lease: %v", err)
	}
	sendCoder, closeCoder := openBridgeClient(t, coderHandle)
	defer closeCoder()

	deniedResp := sendCoder(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"conduit_pm_update","arguments":{"provider":"linear","issue_id":"CON-18","action":"comment","comment":"Unauthorized bot write"}}}`)
	if deniedResp["error"] == nil {
		resObj, _ := deniedResp["result"].(map[string]any)
		if resObj == nil || resObj["isError"] != true {
			t.Fatalf("expected coder pm_update to be denied, got %+v", deniedResp)
		}
	}
}

package plugins_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

const (
	databaseID  = "acme.database"
	queryTool   = "plugin__acme_database__query"
	executeTool = "plugin__acme_database__execute"
)

type agentFixture struct {
	t         *testing.T
	plugins   *appplugins.Service
	approvals *appapprovals.Service
	store     *turso.Store
	runtime   *appmcp.Runtime
	executed  string
}

func newAgentFixture(t *testing.T) *agentFixture {
	ctx := context.Background()
	// The path of a unix socket is short.
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-plugin-tools-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	f := &agentFixture{t: t, executed: filepath.Join(home, "executed")}
	t.Setenv("CONDUIT_TEST_FAKE_DATABASE", f.executed)
	dir := filepath.Join(home, "plugins", "database")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(appplugins.FakeDatabaseManifest()), 0o600); err != nil {
		t.Fatal(err)
	}
	if f.store, err = turso.Open(ctx, filepath.Join(home, "conduit.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.store.Close() })

	started := make(chan struct{})
	f.plugins = appplugins.NewService(appplugins.Config{
		UserPluginsDir: filepath.Join(home, "plugins"),
		StatePath:      filepath.Join(home, "plugins-state.json"),
		PublishLive: func(string, any) {
			<-started
			f.runtime.ToolsChanged()
		},
	})
	t.Cleanup(func() { _ = f.plugins.Shutdown(ctx) })
	registry := domainapprovals.NewExecutorRegistry()
	registry.RegisterFamily(f.plugins.WriteToolNames, f.plugins.ToolApprovalExecutor())
	f.approvals = &appapprovals.Service{Store: f.store.Approvals(), Executor: registry}
	f.runtime, err = appmcp.NewRuntime(appmcp.Config{
		DataDir: home, Transport: transport.Adapter{},
		Registry: mcptools.NewRegistry(mcptools.Ports{ApprovalGate: f.approvals, Plugins: f.plugins}),
	})
	if err != nil {
		t.Fatal(err)
	}
	close(started)
	t.Cleanup(func() { _ = f.runtime.Shutdown(ctx) })
	return f
}

func (f *agentFixture) enable(enabled bool) {
	f.t.Helper()
	ctx := context.Background()
	snap, err := f.plugins.Get(databaseID)
	if err == nil && !snap.Trusted {
		_, err = f.plugins.Approve(ctx, databaseID, snap.Approval.ContentHash)
	}
	if err == nil {
		_, err = f.plugins.SetEnabled(ctx, databaseID, enabled)
	}
	if err != nil {
		f.t.Fatal(err)
	}
}

// written returns what the plugin executed.
func (f *agentFixture) written() string {
	raw, _ := os.ReadFile(f.executed)
	return strings.TrimSpace(string(raw))
}

type agent struct {
	t      *testing.T
	conn   io.Writer
	lines  chan map[string]any
	nextID int
}

func (f *agentFixture) agent(role domainmcp.Role) *agent {
	f.t.Helper()
	handle, err := f.runtime.OpenLease(context.Background(), appmcp.OpenLeaseRequest{
		BotID: "@bot", Role: role, ScopeKind: domainmcp.ScopeProjectThread, ProjectID: "proj-1", ThreadID: "th-1",
	})
	if err != nil {
		f.t.Fatal(err)
	}
	conn, err := transport.DialSession(handle.SocketPath(), time.Second)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { _ = conn.Close(); _ = handle.Revoke("test") })
	if resp, err := transport.SendAuthHandshake(conn, handle.Token(), time.Second); err != nil || !resp.OK {
		f.t.Fatalf("handshake: %+v, %v", resp, err)
	}
	a := &agent{t: f.t, conn: conn, lines: make(chan map[string]any, 100)}
	go func() {
		defer close(a.lines)
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var message map[string]any
			_ = json.Unmarshal(line, &message)
			a.lines <- message
		}
	}()
	a.request("initialize", map[string]any{"protocolVersion": "2025-03-26"})
	_, _ = io.WriteString(conn, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	return a
}

func (a *agent) next(match func(map[string]any) bool) map[string]any {
	a.t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case message, ok := <-a.lines:
			if !ok {
				a.t.Fatal("the connection closed")
			}
			if match(message) {
				return message
			}
		case <-limit:
			a.t.Fatal("no answer from the MCP server")
		}
	}
}

func (a *agent) request(method string, params any) map[string]any {
	a.t.Helper()
	a.nextID++
	id := float64(a.nextID)
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if _, err := a.conn.Write(append(raw, '\n')); err != nil {
		a.t.Fatal(err)
	}
	return a.next(func(m map[string]any) bool { return m["id"] == id })
}

func (a *agent) pluginTools() []string {
	a.t.Helper()
	result := a.request("tools/list", nil)["result"].(map[string]any)
	var names []string
	for _, item := range result["tools"].([]any) {
		if name := item.(map[string]any)["name"].(string); strings.HasPrefix(name, "plugin") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (a *agent) call(tool string, args string) (map[string]any, string) {
	a.t.Helper()
	response := a.request("tools/call", map[string]any{"name": tool, "arguments": json.RawMessage(args)})
	raw, _ := json.Marshal(response)
	result, _ := response["result"].(map[string]any)
	return result, string(raw)
}

func (f *agentFixture) pending(result map[string]any) domainapprovals.ApprovalCard {
	f.t.Helper()
	content, _ := result["structuredContent"].(map[string]any)
	id, _ := content["approval_id"].(string)
	card, err := f.approvals.GetApproval(context.Background(), id)
	if err != nil || card.Status != domainapprovals.StatusPending {
		f.t.Fatalf("no pending card for %v: %+v, %v", result, card, err)
	}
	return card
}

func TestPluginToolsForAgents(t *testing.T) {
	f := newAgentFixture(t)
	coder, reviewer := f.agent(domainmcp.RoleCoder), f.agent(domainmcp.RoleReviewer)
	if tools := coder.pluginTools(); len(tools) != 0 {
		t.Fatalf("a plugin that is off has tools: %v", tools)
	}

	f.enable(true)
	changed := func(m map[string]any) bool { return m["method"] == "notifications/tools/list_changed" }
	coder.next(changed)
	if tools := coder.pluginTools(); !slices.Equal(tools, []string{executeTool, queryTool}) {
		t.Fatalf("the coder has %v", tools)
	}
	if tools := reviewer.pluginTools(); !slices.Equal(tools, []string{queryTool}) {
		t.Fatalf("the reviewer has %v", tools)
	}

	// project_id is an argument of the plugin here, not a project of Conduit.
	result, raw := reviewer.call(queryTool, `{"project_id":"another","sql":"SELECT 1"}`)
	if result["isError"] == true || !strings.Contains(raw, "SELECT 1") || !strings.Contains(raw, databaseID) {
		t.Fatalf("reading: %s", raw)
	}
	if _, raw = reviewer.call(executeTool, `{"sql":"DROP TABLE a"}`); !strings.Contains(raw, "capability_denied") {
		t.Fatalf("the reviewer can write: %s", raw)
	}
	if _, raw = reviewer.call("conduit_request_approval", `{"action_tool":"`+executeTool+`","action_arguments":{}}`); !strings.Contains(raw, "capability_denied") {
		t.Fatalf("the reviewer can ask to write: %s", raw)
	}

	f.enable(false)
	coder.next(changed)
	if tools := coder.pluginTools(); len(tools) != 0 {
		t.Fatalf("the tools stay after the plugin is off: %v", tools)
	}
}

func TestPluginWriteToolRunsOnlyAfterAPersonApproves(t *testing.T) {
	ctx := context.Background()
	f := newAgentFixture(t)
	f.enable(true)
	coder := f.agent(domainmcp.RoleCoder)

	const sql = "UPDATE users\nSET name = 'x'\nWHERE id = 9007199254740993 -- " + "long tail of the query"
	args, _ := json.Marshal(map[string]any{"sql": sql, "id": json.Number("9007199254740993")})
	result, _ := coder.call(executeTool, string(args))
	card := f.pending(result)
	if card.Summary != `Plugin "Database" (acme.database): run "execute", which can change data` {
		t.Fatalf("the card says %q", card.Summary)
	}
	var shown struct {
		SQL string
		ID  json.Number
	}
	if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &shown); err != nil || shown.SQL != sql || shown.ID != "9007199254740993" {
		t.Fatalf("the card does not show the query as it is: %s", card.CanonicalArgsJSON)
	}
	if done := f.written(); done != "" {
		t.Fatalf("it ran before the approval: %s", done)
	}

	for range 2 {
		resolved, err := f.approvals.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: card.ID, ExpectedBindingHash: card.BindingHash})
		if err != nil || resolved.Card.Status != domainapprovals.StatusExecuted {
			t.Fatalf("approve: %+v, %v", resolved.Card, err)
		}
	}
	if done := f.written(); done != card.CanonicalArgsJSON {
		t.Fatalf("it ran %q, the card had %q", done, card.CanonicalArgsJSON)
	}
}

func TestPluginWriteToolWithoutAnApprovalNeverRuns(t *testing.T) {
	ctx := context.Background()
	f := newAgentFixture(t)
	f.enable(true)
	coder := f.agent(domainmcp.RoleCoder)

	result, _ := coder.call(executeTool, `{"sql":"DELETE FROM a"}`)
	dismissed := f.pending(result)
	if _, err := f.approvals.Dismiss(ctx, appapprovals.DismissRequest{ApprovalID: dismissed.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.approvals.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: dismissed.ID}); err == nil {
		t.Fatal("a dismissed card was approved")
	}

	result, _ = coder.call("conduit_request_approval", `{"action_tool":"`+executeTool+`","action_arguments":{"sql":"DELETE FROM b"}}`)
	late := f.pending(result)
	f.approvals.Now = func() time.Time { return late.ExpiresAt.Add(time.Second) }
	if _, err := f.approvals.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: late.ID}); err == nil {
		t.Fatal("an expired card was approved")
	}
	f.approvals.Now = nil

	for name, args := range map[string]string{
		"a secret":             `{"sql":"SET TOKEN 'ghp_abcdefghijklmnopqrstuvwxyz0123456789'"}`,
		"invisible characters": `{"sql":"DROP \u202e TABLE"}`,
		"blank letters":        `{"sql":"DROP \u3164 TABLE"}`,
		"a list":               `["DROP TABLE a"]`,
	} {
		result, raw := coder.call(executeTool, args)
		if result["isError"] != true {
			t.Errorf("arguments with %s got a card: %s", name, raw)
		}
	}

	result, _ = coder.call(executeTool, `{"sql":"DELETE FROM c"}`)
	orphan := f.pending(result)
	f.enable(false)
	if resolved, err := f.approvals.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: orphan.ID}); err != nil || resolved.Card.Status != domainapprovals.StatusConnectorUnavailable {
		t.Fatalf("a plugin that is off: %+v, %v", resolved.Card.Status, err)
	}
	if done := f.written(); done != "" {
		t.Fatalf("it ran without an approval: %s", done)
	}
}

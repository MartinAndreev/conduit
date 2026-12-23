//go:build unix

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
)

type testTermResolver struct{ path string }

func (r testTermResolver) ResolveProjectPath(_ context.Context, _ string) (string, error) {
	return r.path, nil
}

func TestTerminalMCPToolsAndRoleCapabilities(t *testing.T) {
	// 1. Policy check: Coder & Tester have both terminal.read and terminal.exec;
	// Reviewer has terminal.read but NOT terminal.exec.
	coderPol, ok := rules.RolePolicy(rules.RoleCoder)
	if !ok {
		t.Fatal("missing coder policy")
	}
	reviewerPol, ok := rules.RolePolicy(rules.RoleReviewer)
	if !ok {
		t.Fatal("missing reviewer policy")
	}
	hasCap := func(list []rules.Capability, want rules.Capability) bool {
		for _, c := range list {
			if c == want {
				return true
			}
		}
		return false
	}
	if !hasCap(coderPol.Allowed, rules.CapTerminalRead) || !hasCap(coderPol.Allowed, rules.CapTerminalExec) {
		t.Fatalf("coder should have terminal.read + terminal.exec, got %+v", coderPol.Allowed)
	}
	if !hasCap(reviewerPol.Allowed, rules.CapTerminalRead) || hasCap(reviewerPol.Allowed, rules.CapTerminalExec) {
		t.Fatalf("reviewer should have terminal.read ONLY, got %+v", reviewerPol.Allowed)
	}

	// 2. End-to-end tool execution over real PTY service.
	workDir := t.TempDir()
	termSvc := appterminal.NewService(appterminal.Config{
		Projects: testTermResolver{path: workDir},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = termSvc.Shutdown(ctx)
	})

	reg := NewRegistry(Ports{Terminals: termSvc})
	lease := mcp.SessionLease{
		ID: "lease_1",
		SessionIdentity: mcp.SessionIdentity{
			BotID:      "coder",
			Role:       mcp.RoleCoder,
			ScopeKind:  mcp.ScopeProjectThread,
			ProjectID:  "proj_1",
			ThreadID:   "thr_1",
			WorktreeID: "wt_1",
		},
	}

	runEntry, ok := reg.Lookup(mcp.ToolTerminalRun)
	if !ok {
		t.Fatal("conduit_terminal_run not registered")
	}
	resAny, err := runEntry.Execute(context.Background(), reg.Ports(), lease, json.RawMessage(`{
		"tab_name": "tests",
		"command": "echo MCP_PTY_MARKER_99",
		"wait_ms": 400
	}`))
	if err != nil {
		t.Fatalf("conduit_terminal_run failed: %v", err)
	}
	resMap := resAny.(map[string]any)
	if !strings.Contains(resMap["output"].(string), "MCP_PTY_MARKER_99") {
		t.Fatalf("expected MCP_PTY_MARKER_99 in output, got %+v", resMap)
	}

	listEntry, ok := reg.Lookup(mcp.ToolTerminalList)
	if !ok {
		t.Fatal("conduit_terminal_list not registered")
	}
	listRes, err := listEntry.Execute(context.Background(), reg.Ports(), lease, nil)
	if err != nil {
		t.Fatalf("conduit_terminal_list failed: %v", err)
	}
	if listRes.(map[string]any)["count"].(int) != 1 {
		t.Fatalf("expected 1 shared terminal tab, got %+v", listRes)
	}
}

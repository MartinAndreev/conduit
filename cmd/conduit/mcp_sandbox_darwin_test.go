//go:build darwin

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	domain "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/bridge"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

// TestConduitMCPBridgeUnderMacOSSandboxExec exercises the real compiled
// `conduit mcp-bridge` binary under `/usr/bin/sandbox-exec` with:
//   - network=off: (deny network* (remote ip))
//   - protected_paths: (deny file-read* file-write* (subpath "<home>/.conduit"))
//   - sibling isolation: (deny file-read* file-write* (subpath "<RuntimeRoot>"))
//     with allow strictly for this session's own <SessionDir>.
func TestConduitMCPBridgeUnderMacOSSandboxExec(t *testing.T) {
	if _, err := exec.LookPath("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("/usr/bin/sandbox-exec unavailable")
	}

	ctx := context.Background()
	binDir := t.TempDir()
	conduitBin := filepath.Join(binDir, "conduit")
	build := exec.Command("go", "build", "-o", conduitBin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build conduit binary: %v\n%s", err, string(out))
	}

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

	handle, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:             "@coder",
		Role:              domain.RoleCoder,
		ScopeKind:         domain.ScopeProjectThread,
		ProjectID:         "proj-sandbox",
		ThreadID:          "thread-sandbox",
		RunID:             "run-sandbox",
		SessionID:         "sess-sandbox",
		RequireActiveTurn: true,
		RequireHarnessPID: true,
	})
	if err != nil {
		t.Fatalf("OpenLease: %v", err)
	}
	handle.BindTurn("intent-sandbox")

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	conduitDir := filepath.Join(home, ".conduit")
	realConduit, err := filepath.EvalSymlinks(conduitDir)
	if err != nil {
		realConduit = conduitDir
	}
	realRoot, err := filepath.EvalSymlinks(handle.RuntimeRoot())
	if err != nil {
		realRoot = handle.RuntimeRoot()
	}
	realSess, err := filepath.EvalSymlinks(handle.SessionDir())
	if err != nil {
		realSess = handle.SessionDir()
	}

	profile := fmt.Sprintf(`(version 1)
(allow default)
(deny network* (remote ip))
(deny file-read* file-write* (subpath %q))
(deny file-read* file-write* (subpath %q))
(deny file-read* file-write* (subpath %q))
(deny file-read* file-write* (subpath %q))
(allow file-read* file-write* (subpath %q))
(allow file-read* file-write* (subpath %q))
`, conduitDir, realConduit, handle.RuntimeRoot(), realRoot, handle.SessionDir(), realSess)

	cmdCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "/usr/bin/sandbox-exec", "-p", profile,
		conduitBin, "mcp-bridge",
		"--socket", handle.SocketPath(),
		"--owner-pid", strconv.Itoa(handle.OwnerPID()),
		"--token-env", bridge.DefaultTokenEnv,
	)
	cmd.Env = append(os.Environ(), bridge.DefaultTokenEnv+"="+handle.Token())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("StderrPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sandboxed mcp-bridge: %v", err)
	}
	// Bind lease peer-PID check to the spawned sandbox-exec root PID!
	handle.AttachHarnessPID(cmd.Process.Pid)

	r := bufio.NewReader(stdout)
	call := func(line string) map[string]any {
		t.Helper()
		if _, err := io.WriteString(stdin, line+"\n"); err != nil {
			t.Fatalf("write bridge stdin: %v", err)
		}
		respLine, err := r.ReadBytes('\n')
		if err != nil {
			errBytes, _ := io.ReadAll(stderr)
			t.Fatalf("read bridge stdout: %v (stderr=%s)", err, string(errBytes))
		}
		var m map[string]any
		if err := json.Unmarshal(respLine, &m); err != nil {
			t.Fatalf("decode bridge stdout %q: %v", string(respLine), err)
		}
		return m
	}

	// 1. Pre-init server/discover probe -> -32601 without closing.
	disc := call(`{"jsonrpc":"2.0","id":"d1","method":"server/discover"}`)
	if int(disc["error"].(map[string]any)["code"].(float64)) != -32601 {
		t.Fatalf("unexpected server/discover response: %v", disc)
	}

	// 2. Initialize + tools/list.
	initResp := call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if initResp["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("unexpected initialize: %v", initResp)
	}
	listResp := call(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if len(listResp["result"].(map[string]any)["tools"].([]any)) == 0 {
		t.Fatalf("expected non-empty tools/list, got %v", listResp)
	}

	// 3. Create + read TODO inside sandboxed network=off bridge.
	addResp := call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"conduit_update_todo","arguments":{"action":"create","title":"Verified inside sandbox-exec"}}}`)
	if addResp["error"] != nil {
		t.Fatalf("create todo failed inside sandbox: %v", addResp)
	}
	readResp := call(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"conduit_read_todo","arguments":{}}}`)
	rawRead, _ := json.Marshal(readResp)
	if !strings.Contains(string(rawRead), "Verified inside sandbox-exec") {
		t.Fatalf("read todo did not return created item: %s", string(rawRead))
	}

	// 4. Cross-project and forbidden PR merge denials.
	cross := call(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"conduit_read_todo","arguments":{"project_id":"other-project"}}}`)
	if int(cross["error"].(map[string]any)["code"].(float64)) != domain.CodeCrossProjectDenied {
		t.Fatalf("expected CodeCrossProjectDenied, got %v", cross)
	}
	merge := call(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"conduit_pr_merge","arguments":{}}}`)
	if int(merge["error"].(map[string]any)["code"].(float64)) != domain.CodeForbiddenTool {
		t.Fatalf("expected CodeForbiddenTool, got %v", merge)
	}

	// 5. Revoke immediately disconnects the sandboxed bridge and cleans up socket & session dir!
	sockPath := handle.SocketPath()
	sessDir := handle.SessionDir()
	if err := handle.Revoke("sandbox_test_done"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()

	if _, err := os.Lstat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("socket still exists after Revoke: %v", err)
	}
	if _, err := os.Lstat(sessDir); !os.IsNotExist(err) {
		t.Fatalf("session dir still exists after Revoke: %v", err)
	}
}

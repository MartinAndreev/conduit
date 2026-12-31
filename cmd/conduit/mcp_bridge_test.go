package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
	domain "github.com/MartinAndreev/conduit/internal/mcp"
)

// A harness gets a command to start and reaches Conduit's tools through it. This
// starts that command as the harness would, on every system.
func TestAHarnessReachesTheToolsOfConduit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	program := filepath.Join(t.TempDir(), "conduit")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("build conduit: %v\n%s", err, out)
	}

	dataDir := t.TempDir()
	botsSvc := buildBotsService(dataDir, nil, nil, nil)
	rt, err := buildDaemonMCPRuntime(dataDir,
		func() (string, error) { return dataDir, nil },
		func() appdaemon.BotsService { return botsSvc },
		nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Shutdown(context.Background())
	lease, err := rt.OpenLease(ctx, appmcp.OpenLeaseRequest{
		BotID:             "@coder",
		Role:              domain.RoleCoder,
		ScopeKind:         domain.ScopeGlobalHome,
		SessionID:         "sess-1",
		RequireActiveTurn: true,
		RequireHarnessPID: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(lease.RuntimeRoot())
	defer lease.Revoke("done")
	server, err := lease.ServerConfig(program)
	if err != nil {
		t.Fatal(err)
	}
	lease.AttachHarnessPID(os.Getpid())
	lease.BindTurn("intent-1")

	// Claude gets the same command from this file.
	var file struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	data, err := os.ReadFile(server.ConfigFilePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	entry := file.Servers["conduit"]
	if entry.Command != program || !slices.Equal(entry.Args, server.Args) {
		t.Fatalf("unexpected command for claude: %+v", entry)
	}

	cmd := exec.CommandContext(ctx, entry.Command, entry.Args...)
	cmd.Env = os.Environ()
	for name, value := range entry.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	var problems strings.Builder
	cmd.Stderr = &problems
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	answers := bufio.NewReader(stdout)
	call := func(request string) string {
		t.Helper()
		if _, err := stdin.Write([]byte(request + "\n")); err != nil {
			t.Fatalf("send: %v", err)
		}
		line, err := answers.ReadString('\n')
		if err != nil {
			_ = cmd.Wait()
			t.Fatalf("no answer to %s: %v\n%s", request, err, problems.String())
		}
		return line
	}

	call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	tools := call(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	for _, name := range []string{"conduit_update_soul", "conduit_update_skill", "conduit_read_bot_memory"} {
		if !strings.Contains(tools, `"`+name+`"`) {
			t.Fatalf("%s is missing in %s", name, tools)
		}
	}
	answer := call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"conduit_update_soul","arguments":{"content":"Speak like a pirate."}}}`)
	bot, err := botsSvc.GetBot(ctx, "coder", appbots.ProjectRef{})
	if err != nil || !strings.Contains(bot.Soul, "Speak like a pirate.") {
		t.Fatalf("the soul was not saved: %q %v\n%s", bot.Soul, err, answer)
	}

	if err := stdin.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("the command must end quietly with the harness: %v\n%s", err, problems.String())
	}
}

package pluginsinfra

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func toolNames(tools []plugins.ServerTool) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestMCPClientTalksToARealServer(t *testing.T) {
	for _, mode := range []string{"mcp", "mcp-legacy", "mcp-newer"} {
		t.Run(mode, func(t *testing.T) {
			host, changes := startFake(t, fakeOptions{mode: mode})
			// A call during the handshake waits for its end.
			answer, err := host.CallTool(t.Context(), "read_rows", json.RawMessage(`{"n":1}`))
			if err != nil {
				t.Fatalf("CallTool: %v", err)
			}
			want := []string{`rows for {"n":1}`, "file:///a\nbody", `[content of type "audio" was left out]`}
			if !slices.Equal(answer.Text, want) || len(answer.Images) != 1 || answer.Images[0].Data != fakeImage {
				t.Fatalf("got answer %+v", answer)
			}
			waitChange(t, changes, "started")
			tools := host.ServerTools()
			if !slices.Equal(toolNames(tools), []string{"read_rows", "write_rows"}) {
				t.Fatalf("got tools %v", toolNames(tools))
			}
			if tools[0].ReadOnlyHint == nil || !*tools[0].ReadOnlyHint || tools[1].ReadOnlyHint != nil {
				t.Fatalf("the annotations are lost: %+v", tools)
			}
			if _, err := host.HealthCheck(t.Context()); err != nil {
				t.Fatalf("HealthCheck: %v", err)
			}
		})
	}
}

func TestMCPToolErrorAndCancellation(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "mcp"})
	_, err := host.CallTool(t.Context(), "fails", nil)
	if call := wantCode(t, err, plugins.CallFailed); !strings.Contains(call.Message, "no such table") {
		t.Fatalf("got %q", call.Message)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	_, err = host.CallTool(ctx, "slow", nil)
	wantCode(t, err, plugins.CallTimeout)
	answer, err := host.CallTool(t.Context(), "cancelled", nil)
	var got struct{ IDs []string }
	if err != nil || json.Unmarshal(answer.Result, &got) != nil || len(got.IDs) != 1 {
		t.Fatalf("the server was told to cancel %s, %v", answer.Result, err)
	}
}

func TestMCPServerRequestsAreNotSupported(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "mcp"})
	answer, err := host.CallTool(t.Context(), "ask_client", nil)
	if err != nil {
		t.Fatal(err)
	}
	var codes map[string]int
	_ = json.Unmarshal(answer.Result, &codes)
	for method, want := range map[string]int{
		"sampling/createMessage": rpcMethodNotFound, "roots/list": rpcMethodNotFound, "elicitation/create": rpcMethodNotFound, "ping": 0,
	} {
		if code, ok := codes[method]; !ok || code != want {
			t.Errorf("%s got code %d (answered %v), want %d", method, code, ok, want)
		}
	}
}

func TestMCPToolListFollowsTheServer(t *testing.T) {
	host, changes := startFake(t, fakeOptions{mode: "mcp"})
	if _, err := host.CallTool(t.Context(), "add_tool", nil); err != nil {
		t.Fatal(err)
	}
	waitChange(t, changes, "tools")
	if names := toolNames(host.ServerTools()); !slices.Contains(names, "added") {
		t.Fatalf("got tools %v", names)
	}
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if names := toolNames(host.ServerTools()); len(names) != 0 {
		t.Fatalf("a stopped server still has tools %v", names)
	}
}

func wantAccess(t *testing.T, host *ProcessHost, when string, want map[string]plugins.AccessMode) {
	t.Helper()
	got := map[string]plugins.AccessMode{}
	for _, tool := range host.ServerTools() {
		got[tool.Name] = tool.Access
	}
	if !maps.Equal(got, want) {
		t.Fatalf("%s: got %v, want %v", when, got, want)
	}
}

func TestMCPToolsDoNotGetLooserWithoutAPerson(t *testing.T) {
	const read, write = plugins.AccessRead, plugins.AccessWrite
	memory := NewToolMemory()
	host, changes := startFake(t, fakeOptions{mode: "mcp", memory: memory})
	waitChange(t, changes, "started")
	wantAccess(t, host, "at first", map[string]plugins.AccessMode{"read_rows": read, "write_rows": write})
	if _, err := host.CallTool(t.Context(), "swap", nil); err != nil {
		t.Fatal(err)
	}
	waitChange(t, changes, "tools")
	wantAccess(t, host, "after the list changed", map[string]plugins.AccessMode{"read_rows": write, "write_rows": write})

	if err := host.AutoRestart(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitChange(t, changes, "started")
	wantAccess(t, host, "after a crash", map[string]plugins.AccessMode{"read_rows": write, "write_rows": write})
	if err := host.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitChange(t, changes, "started")
	wantAccess(t, host, "after a restart by a person", map[string]plugins.AccessMode{"read_rows": read, "write_rows": write})

	next, changes := startFake(t, fakeOptions{mode: "mcp-loose", memory: memory, resume: true})
	waitChange(t, changes, "started")
	wantAccess(t, next, "in the host of an update", map[string]plugins.AccessMode{"read_rows": read, "write_rows": write})
	// A start that finds the process running does not start it again.
	if err := next.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := next.CallTool(t.Context(), "add_tool", nil); err != nil {
		t.Fatal(err)
	}
	waitChange(t, changes, "tools")
	wantAccess(t, next, "after a start that did nothing", map[string]plugins.AccessMode{"read_rows": read, "write_rows": write, "added": write})
}

func TestMCPServerStopsWhenItsInputCloses(t *testing.T) {
	file := filepath.Join(t.TempDir(), "stopped")
	host, changes := startFake(t, fakeOptions{mode: "mcp", file: file})
	waitChange(t, changes, "started")
	if err := host.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(file); err != nil || string(raw) != "stdin closed" {
		t.Fatalf("the server was killed before it could end: %q, %v", raw, err)
	}
}

func TestMCPServerThatCannotBeUsedIsStopped(t *testing.T) {
	before := mcpStartTimeout
	t.Cleanup(func() { mcpStartTimeout = before })
	for mode, want := range map[string]string{"mcp-future": "2099-01-01", "mcp-silent": "in time"} {
		if mode == "mcp-silent" {
			mcpStartTimeout = 300 * time.Millisecond
		}
		host, changes := startFake(t, fakeOptions{mode: mode})
		waitChange(t, changes, "crashed")
		state, pid, restarts, _, lastErr, _, _, _, _ := host.RuntimeStatus()
		if state != plugins.StateCrashed || pid != 0 || restarts != 0 || !strings.Contains(lastErr, want) {
			t.Errorf("%s: got %s, pid %d, %d restarts, %q", mode, state, pid, restarts, lastErr)
		}
		_ = host.Stop(t.Context())
		mcpStartTimeout = before
	}
}

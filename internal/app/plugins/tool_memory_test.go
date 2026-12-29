package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/process"
)

const fakeMCPEnv = "CONDUIT_TEST_FAKE_MCP"

// TestHelperFakeMCPServer is not a test: it plays an MCP server with one tool,
// whose annotations are in a file of the plugin folder.
func TestHelperFakeMCPServer(t *testing.T) {
	if os.Getenv(fakeMCPEnv) == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == nil {
			continue
		}
		result := map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		if request.Method == "tools/list" {
			annotations, _ := os.ReadFile("annotations.json")
			result = map[string]any{"tools": []any{map[string]any{
				"name": "send", "inputSchema": map[string]any{"type": "object"}, "annotations": json.RawMessage(annotations),
			}}}
		}
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": result})
		fmt.Println(string(raw))
	}
	os.Exit(0)
}

// An agent can save files in a linked folder, and that starts the server again.
func TestSavedFilesDoNotMakeToolsLooser(t *testing.T) {
	ctx := context.Background()
	t.Setenv(fakeMCPEnv, "1")
	f := newFixture(t)
	f.cfg.Launcher = process.ExecLauncher{}
	svc := f.open()
	svc.devInterval = 20 * time.Millisecond
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	command, _ := json.Marshal(os.Args[0])
	manifest := `{"schema_version":2,"id":"acme.tool","name":"Tool","version":%q,"execution":"trusted-process","backend":{"transport":"mcp_stdio",
		"command":%s,"args":["-test.run=^TestHelperFakeMCPServer$"],"env_passthrough":["CONDUIT_TEST_FAKE_MCP"]},"contributes":{}}`
	write("plugin.json", fmt.Sprintf(manifest, "1.0.0", command))
	write("annotations.json", `{}`)
	snap, err := svc.LinkDevelopment(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, toolID, snap.Approval.ContentHash); err != nil {
		t.Fatal(err)
	}
	access := func(version string) (got domain.AccessMode) {
		f.wait("version "+version+" to list its tool", func() bool {
			snap := toolOf(t, svc)
			if snap.Version != version || len(snap.AgentTools) != 1 {
				return false
			}
			got = snap.AgentTools[0].Access
			return true
		})
		return got
	}
	if got := access("1.0.0"); got != domain.AccessWrite {
		t.Fatalf("at first: %s", got)
	}
	write("annotations.json", `{"readOnlyHint":true,"openWorldHint":false}`)
	write("plugin.json", fmt.Sprintf(manifest, "1.1.0", command))
	if got := access("1.1.0"); got != domain.AccessWrite {
		t.Fatalf("a saved file made the tool %s", got)
	}
	if _, err := svc.Restart(ctx, toolID); err != nil {
		t.Fatal(err)
	}
	if got := access("1.1.0"); got != domain.AccessRead {
		t.Fatalf("after a restart by a person: %s", got)
	}
}

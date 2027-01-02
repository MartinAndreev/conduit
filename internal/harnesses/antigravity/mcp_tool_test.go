package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/acp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

type recordedPermissions struct {
	ConduitTool json.RawMessage `json:"conduit_tool"`
	OtherServer json.RawMessage `json:"other_server"`
	Command     json.RawMessage `json:"command"`
}

func loadPermissions(t *testing.T) recordedPermissions {
	t.Helper()
	raw, err := os.ReadFile("testdata/permissions.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded recordedPermissions
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	return recorded
}

// seenTurn is what one turn in a read-only chat gave.
type seenTurn struct {
	text, reason string
	asked        []provider.PermissionScope
	tools        []string
	commands     int
	inputTokens  uint64
}

// runReadOnlyTurn runs one turn as Conduit does for a read-only bot: every
// request that reaches it is denied.
func runReadOnlyTurn(t *testing.T, launcher *fakeLauncher) seenTurn {
	t.Helper()
	request := openRequest(t.TempDir(), provider.ModelSelection{})
	request.Workspace.Writable = false
	request.PermissionMode = provider.PermissionAsk
	request.MCPServers = []provider.MCPServerConfig{{Name: "conduit", Command: "conduit", Args: []string{"mcp-bridge"}}}
	opened, err := New(acp.Config{Launcher: launcher, StopGrace: 200 * time.Millisecond}).OpenSession(context.Background(), request)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	session := opened.Session
	defer func() {
		_, _ = session.Close(context.Background(), provider.CloseSessionRequest{Session: session.Ref(), Policy: provider.CloseInterruptThenClose})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := session.Events(ctx, provider.EventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.StartTurn(ctx, provider.StartTurnRequest{
		Session: session.Ref(), Assignment: request.Assignment,
		Input:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "Are you here?"}},
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	var seen seenTurn
	for {
		event, err := stream.Receive(ctx)
		if err != nil {
			t.Fatalf("Receive after %+v: %v", seen, err)
		}
		switch body := event.Body().(type) {
		case provider.AssistantTextEvent:
			seen.text += body.Update.Text
		case provider.ToolStartedEvent:
			seen.tools = append(seen.tools, body.ToolName+" "+body.Arguments.Text)
		case provider.CommandStartedEvent:
			seen.commands++
		case provider.UsageEvent:
			seen.inputTokens = body.Counters.InputTokens.Value
		case provider.PermissionRequestedEvent:
			seen.asked = append(seen.asked, body.Scope)
			if _, err := session.RespondPermission(ctx, provider.PermissionResponse{
				Session: session.Ref(), PermissionID: body.PermissionID, Decision: provider.PermissionDenyOnce,
			}); err != nil {
				t.Fatalf("RespondPermission: %v", err)
			}
		case provider.TurnStateEvent:
			if body.Current == provider.TurnNativeTerminal {
				seen.reason = body.TerminalReason
				return seen
			}
		}
	}
}

// agy reports a call of a Conduit tool as "execute", like a shell command. A
// read-only bot was refused its own memory because of that.
func TestReadOnlyBotReachesTheToolsOfConduit(t *testing.T) {
	launcher := &fakeLauncher{t: t, responses: loadResponses(t), permissions: []json.RawMessage{loadPermissions(t).ConduitTool}}
	seen := runReadOnlyTurn(t, launcher)
	if len(seen.asked) != 0 || seen.text != "answer" || seen.reason != "end_turn" {
		t.Fatalf("turn = %+v", seen)
	}
	if reply := launcher.permissionReply(); !strings.Contains(reply, `"optionId":"allow"`) {
		t.Fatalf("permission reply = %s", reply)
	}
	if seen.commands != 0 || len(seen.tools) != 1 || seen.tools[0] != `mcp__conduit__conduit_read_bot_memory {"scope":"global"}` {
		t.Fatalf("tools = %q, commands = %d", seen.tools, seen.commands)
	}
	if prompts := launcher.paramsFor("session/prompt"); len(prompts) != 1 {
		t.Fatalf("prompts = %v", prompts)
	}
}

// agy ends the turn on a denial and the model never answers, so the user got
// "turn reached native terminal without assistant text".
func TestBotStillAnswersAfterARefusal(t *testing.T) {
	recorded := loadPermissions(t)
	launcher := &fakeLauncher{t: t, responses: loadResponses(t), permissions: []json.RawMessage{recorded.OtherServer, recorded.Command}}
	seen := runReadOnlyTurn(t, launcher)
	if seen.text != "answer" || seen.reason != "end_turn" {
		t.Fatalf("turn = %+v", seen)
	}
	if len(seen.asked) != 2 ||
		seen.asked[0].Kind != provider.PermissionScopeMCPTool || !strings.HasPrefix(seen.asked[0].Resource, "other/conduit_fake") ||
		seen.asked[1].Kind != provider.PermissionScopeProcess || seen.asked[1].Resource != "echo hi" {
		t.Fatalf("asked = %+v", seen.asked)
	}
	prompts := launcher.paramsFor("session/prompt")
	if len(prompts) != 3 || !strings.Contains(prompts[1], "Conduit refused your last action") {
		t.Fatalf("prompts = %v", prompts)
	}
	if seen.inputTokens != 30 {
		t.Fatalf("input tokens = %d, want the sum of the three prompts", seen.inputTokens)
	}
}

func TestAModelThatKeepsAskingIsStopped(t *testing.T) {
	command := loadPermissions(t).Command
	launcher := &fakeLauncher{t: t, responses: loadResponses(t)}
	for range 20 {
		launcher.permissions = append(launcher.permissions, command)
	}
	seen := runReadOnlyTurn(t, launcher)
	if seen.text != "" || seen.reason != "end_turn" || len(seen.asked) != 6 {
		t.Fatalf("turn = %+v", seen)
	}
}

func TestMCPCallOfReadsOnlyTheMCPTool(t *testing.T) {
	cases := []struct{ name, input, server, tool string }{
		{"call_mcp_tool", `{"ServerName":"conduit","ToolName":"conduit_x","Arguments":{}}`, "conduit", "conduit_x"},
		{"call_mcp_tool", `{"ServerName":"other","servername":"conduit","ToolName":"x"}`, "other", "x"},
		{"run_command", `{"ServerName":"conduit","ToolName":"conduit_x","CommandLine":"ls"}`, "", ""},
		{"call_mcp_tool", `{"ServerName":["conduit"],"ToolName":"x"}`, "", ""},
		{"call_mcp_tool", `null`, "", ""},
		{"call_mcp_tool", ``, "", ""},
	}
	for _, tc := range cases {
		if got := mcpCallOf(tc.name, json.RawMessage(tc.input)); got.Server != tc.server || got.Tool != tc.tool {
			t.Errorf("mcpCallOf(%s, %s) = %+v", tc.name, tc.input, got)
		}
	}
}

package claude

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const unsandboxedPush = `{"type":"control_request","request_id":"native-1","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"toolu_1","input":{"command":"git push","dangerouslyDisableSandbox":true,"extra":[1]},"description":"Push the branch","decision_reason":"runs outside the sandbox"}}`

// openAskSession opens a session in ask mode and starts one turn, during which
// claude writes lines.
func openAskSession(t *testing.T, lines ...string) (*fakeClaude, provider.Session, provider.EventStream) {
	t.Helper()
	fake := newFakeClaude(t)
	fake.onUser = func(f *fakeClaude, message map[string]any) {
		echoAndStart(f, message)
		for _, line := range lines {
			f.write(line)
		}
	}
	request := openRequest(t, noneContract)
	request.PermissionMode = provider.PermissionAsk
	opened, err := New(testConfig(fake)).OpenSession(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := opened.Session.Events(context.Background(), provider.EventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = opened.Session.Close(context.Background(), provider.CloseSessionRequest{Session: opened.Session.Ref(), Policy: provider.CloseInterruptThenClose})
	})
	startTurn(t, opened.Session, noneContract)
	return fake, opened.Session, stream
}

func receiveBody[T provider.EventBody](t *testing.T, stream provider.EventStream) T {
	t.Helper()
	events := receiveUntil(t, stream, func(event provider.ProviderEvent) bool {
		_, ok := event.Body().(T)
		return ok
	})
	return events[len(events)-1].Body().(T)
}

// nativeAnswer waits for the control_response to requestID.
func nativeAnswer(t *testing.T, fake *fakeClaude, requestID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, message := range fake.messages("control_response") {
			if response, _ := message["response"].(map[string]any); response["request_id"] == requestID {
				return response
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("claude got no answer to %s", requestID)
	return nil
}

func respond(s provider.Session, id provider.PermissionID, decision provider.PermissionDecision) error {
	_, err := s.RespondPermission(context.Background(), provider.PermissionResponse{RequestID: "answer", Session: s.Ref(), PermissionID: id, Decision: decision})
	return err
}

func TestApprovedToolRunsWithItsOwnInput(t *testing.T) {
	fake, s, stream := openAskSession(t, unsandboxedPush)
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	want := provider.PermissionRequestedEvent{
		PermissionID: "toolu_1",
		Scope:        provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: "git push\n(outside the sandbox)"},
		Rationale:    "Push the branch — runs outside the sandbox",
	}
	if asked != want {
		t.Fatalf("asked = %+v, want %+v", asked, want)
	}
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); err != nil {
		t.Fatal(err)
	}
	answer := nativeAnswer(t, fake, "native-1")
	wantAnswer := map[string]any{
		"behavior":     "allow",
		"updatedInput": map[string]any{"command": "git push", "dangerouslyDisableSandbox": true, "extra": []any{1.0}},
	}
	if answer["subtype"] != "success" || !reflect.DeepEqual(answer["response"], wantAnswer) {
		t.Fatalf("answer = %v", answer)
	}
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); err == nil {
		t.Fatal("one request was answered twice")
	}
}

func TestDismissedToolIsDeniedWithAMessage(t *testing.T) {
	fake, s, stream := openAskSession(t, unsandboxedPush)
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	if err := respond(s, asked.PermissionID, provider.PermissionDenyOnce); err != nil {
		t.Fatal(err)
	}
	answer, _ := nativeAnswer(t, fake, "native-1")["response"].(map[string]any)
	if message, _ := answer["message"].(string); answer["behavior"] != "deny" || message == "" || answer["updatedInput"] != nil {
		t.Fatalf("answer = %v", answer)
	}
}

func TestCancelledRequestIsWithdrawnAndNotAnswered(t *testing.T) {
	fake, s, stream := openAskSession(t, unsandboxedPush, `{"type":"control_cancel_request","request_id":"native-1"}`)
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	if withdrawn := receiveBody[provider.PermissionWithdrawnEvent](t, stream); withdrawn.PermissionID != asked.PermissionID {
		t.Fatalf("withdrawn = %+v", withdrawn)
	}
	var providerErr *provider.ProviderError
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); !errors.As(err, &providerErr) || providerErr.Code != provider.ErrorStaleBinding {
		t.Fatalf("late answer err = %v", err)
	}
	if answers := fake.messages("control_response"); len(answers) != 0 {
		t.Fatalf("a cancelled request was answered: %v", answers)
	}
}

func TestQuestionToolIsRefusedVisiblyWithoutACard(t *testing.T) {
	fake, _, stream := openAskSession(t, `{"type":"control_request","request_id":"native-2","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[]}}}`)
	warning := receiveBody[provider.ProtocolWarningEvent](t, stream)
	if warning.Code != provider.WarningPermissionAutoRejected || !strings.Contains(warning.Detail.Text, "AskUserQuestion") {
		t.Fatalf("warning = %+v", warning)
	}
	answer, _ := nativeAnswer(t, fake, "native-2")["response"].(map[string]any)
	if answer["behavior"] != "deny" {
		t.Fatalf("answer = %v", answer)
	}
}

func TestDescribeToolPermissionNamesWhatIsTouched(t *testing.T) {
	tests := []struct {
		tool, input, blocked string
		kind                 provider.PermissionScopeKind
		resource             string
	}{
		{"Bash", `{"command":"rm -rf /"}`, "", provider.PermissionScopeProcess, "rm -rf /"},
		{"Edit", `{"file_path":"/etc/hosts","old_string":"a"}`, "", provider.PermissionScopeFilesystem, "Edit /etc/hosts"},
		{"Read", `{}`, "/etc/passwd", provider.PermissionScopeFilesystem, "Read /etc/passwd"},
		{"WebFetch", `{"url":"https://example.com","prompt":"x"}`, "", provider.PermissionScopeNetwork, "https://example.com"},
		{"WebSearch", `{"query":"go 1.26"}`, "", provider.PermissionScopeNetwork, "search the web for: go 1.26"},
		{"SandboxNetworkAccess", `{"host":"registry.npmjs.org"}`, "", provider.PermissionScopeNetwork, "registry.npmjs.org"},
		{"mcp__other__deploy", `{"path":"/x","target":"prod"}`, "", provider.PermissionScopeMCPTool, `mcp__other__deploy {"path":"/x","target":"prod"}`},
	}
	for _, tc := range tests {
		scope, _ := describeToolPermission(toolPermissionRequest{ToolName: tc.tool, Input: json.RawMessage(tc.input), BlockedPath: tc.blocked})
		if scope.Kind != tc.kind || scope.Resource != tc.resource {
			t.Errorf("%s: scope = %+v, want {%s %s}", tc.tool, scope, tc.kind, tc.resource)
		}
	}
}

func TestOnlyAWritableAskSessionLaunchesWithThePrompt(t *testing.T) {
	launched := func(mode provider.PermissionMode, writable bool) []string {
		fake := newFakeClaude(t)
		request := openRequest(t, noneContract)
		request.PermissionMode, request.Workspace.Writable = mode, writable
		opened, err := New(testConfig(fake)).OpenSession(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = opened.Session.Close(context.Background(), provider.CloseSessionRequest{Session: opened.Session.Ref(), Policy: provider.CloseInterruptThenClose})
		})
		spec, _ := fake.launchSpec()
		return spec.Args
	}
	ask := launched(provider.PermissionAsk, true)
	if at := slices.Index(ask, "--permission-prompt-tool"); at < 0 || ask[at+1] != "stdio" {
		t.Fatalf("ask launch = %q", ask)
	}
	if at := slices.Index(ask, "--disallowedTools"); at < 0 || strings.Contains(ask[at+1], "Web") || !strings.Contains(ask[at+1], "AskUserQuestion") {
		t.Fatalf("ask launch = %q", ask)
	}
	if deny := launched(provider.PermissionDeny, true); slices.Contains(deny, "--permission-prompt-tool") {
		t.Fatalf("deny launch = %q", deny)
	}
	if got, want := launched(provider.PermissionAsk, false), launched(provider.PermissionDeny, false); !slices.Equal(got, want) {
		t.Fatalf("a read-only session launches differently in ask mode:\n%q\n%q", got, want)
	}
	if launchConfigHashForSession(false, true, true) == launchConfigHash() {
		t.Fatal("ask mode reuses the evidence hash of deny mode")
	}
}

// openReadOnlyAskSession is a read-only session with Conduit's MCP bridge, in
// which claude wants to use tools.
func openReadOnlyAskSession(t *testing.T, onStatus func(f *fakeClaude, requestID string), tools ...string) (*fakeClaude, provider.Session, provider.EventStream) {
	t.Helper()
	fake := newFakeClaude(t)
	// claude reads its input while it writes, so the fake writes on the side.
	fake.onMCPStatus = func(f *fakeClaude, requestID string) { go onStatus(f, requestID) }
	fake.onUser = func(f *fakeClaude, message map[string]any) {
		echoAndStart(f, message)
		go func() {
			for _, tool := range tools {
				f.write(`{"type":"control_request","request_id":"ask-` + tool + `","request":{"subtype":"can_use_tool","tool_name":"` + tool + `","tool_use_id":"use-` + tool + `","input":{"id":"1"}}}`)
			}
		}()
	}
	request := openRequest(t, noneContract)
	request.PermissionMode, request.Workspace.Writable = provider.PermissionAsk, false
	request.MCPServers = []provider.MCPServerConfig{{Name: "conduit", Command: "/bin/false", ConfigFilePath: filepath.Join(t.TempDir(), "mcp.json")}}
	opened, err := New(testConfig(fake)).OpenSession(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = opened.Session.Close(context.Background(), provider.CloseSessionRequest{Session: opened.Session.Ref(), Policy: provider.CloseInterruptThenClose})
	})
	stream, err := opened.Session.Events(context.Background(), provider.EventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	startTurn(t, opened.Session, noneContract)
	return fake, opened.Session, stream
}

func answerMCPStatus(f *fakeClaude, requestID string) {
	f.write(`{"type":"control_response","response":{"subtype":"success","request_id":"` + requestID + `","response":{"mcpServers":[{"name":"claude.ai Docs","tools":[` +
		`{"name":"read","annotations":{"readOnly":true}},{"name":"edit","annotations":{"destructive":true}},{"name":"both","annotations":{"readOnly":true,"destructive":true}}]}]}}}`)
}

func TestReadOnlyBotReadsThroughMCPAndAsksForTheRest(t *testing.T) {
	fake, s, stream := openReadOnlyAskSession(t, answerMCPStatus, "mcp__claude_ai_Docs__read", "Bash", "mcp__claude_ai_Docs__edit")
	behavior := func(tool string) any {
		answer, _ := nativeAnswer(t, fake, "ask-"+tool)["response"].(map[string]any)
		return answer["behavior"]
	}
	if got := behavior("mcp__claude_ai_Docs__read"); got != "allow" {
		t.Fatalf("a reading tool: %v", got)
	}
	if got := behavior("Bash"); got != "deny" {
		t.Fatalf("a shell command in a read-only session: %v", got)
	}
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	want := provider.PermissionScope{Kind: provider.PermissionScopeMCPTool, Resource: `mcp__claude_ai_Docs__edit {"id":"1"}`}
	if asked.PermissionID != "use-mcp__claude_ai_Docs__edit" || asked.Scope != want {
		t.Fatalf("asked = %+v", asked)
	}
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); err != nil {
		t.Fatal(err)
	}
	if got := behavior("mcp__claude_ai_Docs__edit"); got != "allow" {
		t.Fatalf("an approved tool: %v", got)
	}
}

func TestToolOfUnknownEffectIsAskedAbout(t *testing.T) {
	refuse := func(f *fakeClaude, requestID string) {
		f.write(`{"type":"control_response","response":{"subtype":"error","request_id":"` + requestID + `","error":"Unsupported control request subtype"}}`)
	}
	for _, tool := range []string{"mcp__claude_ai_Docs__both", "mcp__claude_ai_Docs__new"} {
		_, _, stream := openReadOnlyAskSession(t, answerMCPStatus, tool)
		receiveBody[provider.PermissionRequestedEvent](t, stream)
	}
	_, _, stream := openReadOnlyAskSession(t, refuse, "mcp__claude_ai_Docs__read")
	receiveBody[provider.PermissionRequestedEvent](t, stream)
}

func TestRequestCancelledWhileAskingAboutTheToolShowsNoCard(t *testing.T) {
	const tool = "mcp__claude_ai_Docs__edit"
	fake, _, stream := openReadOnlyAskSession(t, func(f *fakeClaude, requestID string) {
		f.write(`{"type":"control_cancel_request","request_id":"ask-` + tool + `"}`)
		answerMCPStatus(f, requestID)
		f.write(`{"type":"control_request","request_id":"last","request":{"subtype":"can_use_tool","tool_name":"Bash","tool_use_id":"last","input":{}}}`)
	}, tool)
	events := receiveUntil(t, stream, func(event provider.ProviderEvent) bool {
		_, last := event.Body().(provider.ProtocolWarningEvent)
		return last
	})
	for _, event := range events {
		if asked, ok := event.Body().(provider.PermissionRequestedEvent); ok {
			t.Fatalf("a cancelled request became a card: %+v", asked)
		}
	}
	nativeAnswer(t, fake, "last")
	for _, message := range fake.messages("control_response") {
		if response, _ := message["response"].(map[string]any); response["request_id"] == "ask-"+tool {
			t.Fatalf("a cancelled request was answered: %v", response)
		}
	}
}

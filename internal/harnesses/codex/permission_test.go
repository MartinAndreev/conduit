package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// approvalServer is an App Server that writes lines after turn/start and
// records everything the adapter sends.
type approvalServer struct {
	lines []string
	// onlyPlainPolicies refuses an approval policy that is not a word.
	onlyPlainPolicies bool

	mu       sync.Mutex
	received []map[string]any
}

func (l *approvalServer) Start(processruntime.Spec) (processruntime.Process, error) {
	serverInput, clientInput := io.Pipe()
	clientOutput, serverOutput := io.Pipe()
	proc := &scriptedProcess{stdin: clientInput, stdout: clientOutput, stderr: io.NopCloser(&emptyReader{}), done: make(chan struct{}), serverInput: serverInput, serverOutput: serverOutput}
	go func() {
		defer close(proc.done)
		defer serverOutput.Close()
		scanner := bufio.NewScanner(serverInput)
		for scanner.Scan() {
			var message map[string]any
			if json.Unmarshal(scanner.Bytes(), &message) != nil {
				continue
			}
			_ = lockscope.WithMutexLock(&l.mu, func() error {
				l.received = append(l.received, message)
				return nil
			})
			if message["id"] == nil || message["method"] == nil {
				continue
			}
			result := map[string]any{}
			switch message["method"] {
			case "thread/start":
				result["thread"] = map[string]any{"id": "thread-1"}
			case "turn/start":
				result["turn"] = map[string]any{"id": "turn-1"}
			}
			reply := map[string]any{"id": message["id"], "result": result}
			params, _ := message["params"].(map[string]any)
			if _, plain := params["approvalPolicy"].(string); l.onlyPlainPolicies && message["method"] == "thread/start" && !plain {
				reply = map[string]any{"id": message["id"], "error": map[string]any{"code": -32600, "message": "unknown variant"}}
			}
			out, _ := json.Marshal(reply)
			if message["method"] == "turn/start" {
				out = append(out, "\n"+strings.Join(l.lines, "\n")...)
			}
			if _, err := serverOutput.Write(append(out, '\n')); err != nil {
				return
			}
		}
	}()
	return proc, nil
}

func (l *approvalServer) find(match func(map[string]any) bool) map[string]any {
	var found map[string]any
	_ = lockscope.WithMutexLock(&l.mu, func() error {
		for _, message := range l.received {
			if match(message) {
				found = message
			}
		}
		return nil
	})
	return found
}

// answerTo waits for the adapter's answer to the native request id.
func (l *approvalServer) answerTo(t *testing.T, id float64) map[string]any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if answer := l.find(func(m map[string]any) bool { return m["method"] == nil && m["id"] == id }); answer != nil {
			return answer
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("Codex got no answer to request %v", id)
	return nil
}

func openApprovalSession(t *testing.T, mode provider.PermissionMode, sandbox SandboxMode, lines ...string) (*approvalServer, provider.Session, provider.EventStream) {
	t.Helper()
	server := &approvalServer{lines: lines}
	opened, err := New(Config{Launcher: server, Sandbox: sandbox, CloseGrace: 20 * time.Millisecond}).OpenSession(context.Background(), provider.OpenSessionRequest{
		Assignment: testAssignment(1), Workspace: provider.WorkspaceBinding{Path: t.TempDir(), Writable: true},
		Model: provider.ModelSelection{ModelID: "model"}, ResultContract: robustnessContract, PermissionMode: mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := opened.Session
	t.Cleanup(func() {
		_, _ = s.Close(context.Background(), provider.CloseSessionRequest{Session: s.Ref(), Policy: provider.CloseInterruptThenClose})
	})
	stream, err := s.Events(context.Background(), provider.EventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartTurn(context.Background(), provider.StartTurnRequest{Session: s.Ref(), Assignment: testAssignment(1), Input: []provider.InputPart{{Kind: provider.InputInstruction, Text: "work"}}, ResultContract: robustnessContract}); err != nil {
		t.Fatal(err)
	}
	return server, s, stream
}

func receiveBody[T provider.EventBody](t *testing.T, stream provider.EventStream) T {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for {
		event, err := stream.Receive(ctx)
		if err != nil {
			t.Fatalf("stream ended before %T: %v", *new(T), err)
		}
		if body, ok := event.Body().(T); ok {
			return body
		}
	}
}

func respond(s provider.Session, id provider.PermissionID, decision provider.PermissionDecision) error {
	_, err := s.RespondPermission(context.Background(), provider.PermissionResponse{RequestID: "answer", Session: s.Ref(), PermissionID: id, Decision: decision})
	return err
}

// The shapes are those that codex-cli 0.180.0 sent to a stand-in client.
func TestApprovalRequestsReachTheHumanAndTheAnswerReachesCodex(t *testing.T) {
	const (
		patchStarted = `{"method":"item/started","params":{"threadId":"thread-1","turnId":"turn-1","item":{"type":"fileChange","id":"patch-1","changes":[{"path":"/etc/a","kind":{"type":"add"}},{"path":"/etc/b","kind":{"type":"update"}}]}}}`
		rights       = `{"fileSystem":{"entries":[{"access":"write","path":{"type":"path","path":"/var/data"}},{"access":"read","path":{"type":"special","value":{"kind":"root"}}}]},"network":{"enabled":true}}`
	)
	var requestedRights any
	_ = json.Unmarshal([]byte(rights), &requestedRights)
	tests := []struct {
		name        string
		lines       []string
		want        provider.PermissionRequestedEvent
		allow, deny any
	}{
		{
			name:  "command",
			lines: []string{`{"id":7,"method":"item/commandExecution/requestApproval","params":{"itemId":"call-1","threadId":"thread-1","turnId":"turn-1","command":"/bin/zsh -lc 'git push'","cwd":"/elsewhere","reason":"May I push?"}}`},
			want:  provider.PermissionRequestedEvent{PermissionID: "call-1", Scope: provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: "/bin/zsh -lc 'git push'\n(in /elsewhere)"}, Rationale: "May I push?"},
			allow: map[string]any{"decision": "accept"}, deny: map[string]any{"decision": "decline"},
		},
		{
			name:  "network",
			lines: []string{`{"id":7,"method":"item/commandExecution/requestApproval","params":{"itemId":"call-1","approvalId":"net-1","networkApprovalContext":{"host":"example.com","protocol":"https"}}}`},
			want:  provider.PermissionRequestedEvent{PermissionID: "net-1", Scope: provider.PermissionScope{Kind: provider.PermissionScopeNetwork, Resource: "https://example.com"}},
			allow: map[string]any{"decision": "accept"}, deny: map[string]any{"decision": "decline"},
		},
		{
			name:  "patch",
			lines: []string{patchStarted, `{"id":7,"method":"item/fileChange/requestApproval","params":{"itemId":"patch-1"}}`},
			want:  provider.PermissionRequestedEvent{PermissionID: "patch-1", Scope: provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: "/etc/a, /etc/b"}},
			allow: map[string]any{"decision": "accept"}, deny: map[string]any{"decision": "decline"},
		},
		{
			name:  "extra rights",
			lines: []string{`{"id":7,"method":"item/permissions/requestApproval","params":{"itemId":"call-2","cwd":"/w","permissions":` + rights + `}}`},
			want:  provider.PermissionRequestedEvent{PermissionID: "call-2", Scope: provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: `write /var/data, read {"type":"special","value":{"kind":"root"}}, use the network without limits (until the end of this turn)`}},
			allow: map[string]any{"permissions": requestedRights, "scope": "turn"}, deny: map[string]any{"permissions": map[string]any{}, "scope": "turn"},
		},
		{
			name:  "tool of another MCP server",
			lines: []string{`{"id":7,"method":"mcpServer/elicitation/request","params":{"serverName":"jira","message":"Allow it?","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"close","tool_params":{"key":"A-1"}}}}`},
			want:  provider.PermissionRequestedEvent{PermissionID: "permission-1", Scope: provider.PermissionScope{Kind: provider.PermissionScopeMCPTool, Resource: `jira/close {"key":"A-1"}`}, Rationale: "Allow it?"},
			allow: map[string]any{"action": "accept"}, deny: map[string]any{"action": "decline"},
		},
	}
	for _, tc := range tests {
		for decision, want := range map[provider.PermissionDecision]any{provider.PermissionAllowOnce: tc.allow, provider.PermissionDenyOnce: tc.deny} {
			t.Run(tc.name+" "+string(decision), func(t *testing.T) {
				server, s, stream := openApprovalSession(t, provider.PermissionAsk, SandboxWorkspaceWrite, tc.lines...)
				asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
				if asked != tc.want {
					t.Fatalf("asked = %+v\nwant    %+v", asked, tc.want)
				}
				if err := respond(s, asked.PermissionID, decision); err != nil {
					t.Fatal(err)
				}
				if got := server.answerTo(t, 7)["result"]; !reflect.DeepEqual(got, want) {
					t.Fatalf("answer = %v, want %v", got, want)
				}
				if err := respond(s, asked.PermissionID, decision); err == nil {
					t.Fatal("one request was answered twice")
				}
			})
		}
	}
}

func TestResolvedRequestIsWithdrawn(t *testing.T) {
	_, s, stream := openApprovalSession(t, provider.PermissionAsk, SandboxWorkspaceWrite,
		`{"id":7,"method":"item/commandExecution/requestApproval","params":{"itemId":"call-1","command":"ls"}}`,
		`{"method":"serverRequest/resolved","params":{"threadId":"thread-1","requestId":7}}`)
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	if withdrawn := receiveBody[provider.PermissionWithdrawnEvent](t, stream); withdrawn.PermissionID != asked.PermissionID {
		t.Fatalf("withdrawn = %+v", withdrawn)
	}
	var providerErr *provider.ProviderError
	if err := respond(s, asked.PermissionID, provider.PermissionAllowOnce); !errors.As(err, &providerErr) || providerErr.Code != provider.ErrorStaleBinding {
		t.Fatalf("late answer err = %v", err)
	}
}

func TestFormFromAnMCPServerIsDeclinedVisibly(t *testing.T) {
	server, _, stream := openApprovalSession(t, provider.PermissionAsk, SandboxWorkspaceWrite,
		`{"id":7,"method":"mcpServer/elicitation/request","params":{"serverName":"jira","message":"Which project?"}}`)
	warning := receiveBody[provider.ProtocolWarningEvent](t, stream)
	if warning.Code != provider.WarningPermissionAutoRejected || !strings.Contains(warning.Detail.Text, "Which project?") {
		t.Fatalf("warning = %+v", warning)
	}
	if got := server.answerTo(t, 7)["result"]; !reflect.DeepEqual(got, map[string]any{"action": "decline"}) {
		t.Fatalf("answer = %v", got)
	}
}

func TestOnlyAWritableAskSessionMakesCodexAsk(t *testing.T) {
	const command = `{"id":7,"method":"item/commandExecution/requestApproval","params":{"itemId":"call-1","command":"ls"}}`
	tests := []struct {
		name             string
		mode             provider.PermissionMode
		sandbox          SandboxMode
		policy, reviewer any
	}{
		{"ask", provider.PermissionAsk, SandboxWorkspaceWrite, "on-request", "user"},
		{"deny", provider.PermissionDeny, SandboxWorkspaceWrite, "never", nil},
		{"read-only", provider.PermissionAsk, SandboxReadOnly, "never", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, _, stream := openApprovalSession(t, tc.mode, tc.sandbox, command)
			start := server.find(func(m map[string]any) bool { return m["method"] == "thread/start" })
			params, _ := start["params"].(map[string]any)
			if params["approvalPolicy"] != tc.policy || params["approvalsReviewer"] != tc.reviewer {
				t.Fatalf("thread/start = %v", params)
			}
			if tc.policy == "on-request" {
				return
			}
			if warning := receiveBody[provider.ProtocolWarningEvent](t, stream); warning.Code != "unsupported_server_request" {
				t.Fatalf("warning = %+v", warning)
			}
			if answer := server.answerTo(t, 7); answer["error"] == nil {
				t.Fatalf("answer = %v, want an error", answer)
			}
		})
	}
}

func TestReadOnlyCodexAsksOnlyAboutMCPTools(t *testing.T) {
	const tool = `{"id":8,"method":"mcpServer/elicitation/request","params":{"serverName":"jira","message":"Allow it?","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"close","tool_params":{}}}}`
	const command = `{"id":7,"method":"item/commandExecution/requestApproval","params":{"itemId":"call-1","command":"ls"}}`
	open := func(server *approvalServer) (provider.Session, provider.EventStream) {
		opened, err := New(Config{Launcher: server, Sandbox: SandboxReadOnly, CloseGrace: 20 * time.Millisecond}).OpenSession(context.Background(), provider.OpenSessionRequest{
			Assignment: testAssignment(1), Workspace: provider.WorkspaceBinding{Path: t.TempDir()},
			Model: provider.ModelSelection{ModelID: "model"}, ResultContract: robustnessContract, PermissionMode: provider.PermissionAsk,
			MCPServers: []provider.MCPServerConfig{{Name: "conduit", Command: "/bin/false"}},
		})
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
		return opened.Session, stream
	}
	policy := func(server *approvalServer) any {
		params, _ := server.find(func(m map[string]any) bool { return m["method"] == "thread/start" })["params"].(map[string]any)
		return params["approvalPolicy"]
	}

	server := &approvalServer{lines: []string{command, tool}}
	s, stream := open(server)
	granular, _ := policy(server).(map[string]any)
	allowed, _ := granular["granular"].(map[string]any)
	if allowed["mcp_elicitations"] != true || allowed["sandbox_approval"] != false {
		t.Fatalf("policy = %v", granular)
	}
	if _, err := s.StartTurn(context.Background(), provider.StartTurnRequest{
		Session: s.Ref(), Assignment: testAssignment(1),
		Input: []provider.InputPart{{Kind: provider.InputInstruction, Text: "work"}}, ResultContract: robustnessContract,
	}); err != nil {
		t.Fatal(err)
	}
	asked := receiveBody[provider.PermissionRequestedEvent](t, stream)
	if asked.Scope.Kind != provider.PermissionScopeMCPTool {
		t.Fatalf("asked = %+v", asked)
	}
	if answer := server.answerTo(t, 7); answer["error"] == nil {
		t.Fatalf("a command in a read-only session: %v", answer)
	}

	older := &approvalServer{onlyPlainPolicies: true}
	open(older)
	if got := policy(older); got != "never" {
		t.Fatalf("an older Codex got the policy %v", got)
	}
}

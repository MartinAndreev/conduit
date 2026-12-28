package acp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestPermissionAskRoundTrip(t *testing.T) {
	answeredCh := make(chan string, 1)
	launcher := &fakeLauncher{serve: func(conn *agentConn) {
		for {
			frame, ok := conn.next()
			if !ok {
				return
			}
			switch frame.Method {
			case "initialize":
				conn.reply(frame.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}})
			case "session/new":
				conn.reply(frame.ID, map[string]any{"sessionId": "native-ask-1"})
			case "session/prompt":
				// Ask host for permission to run a shell command.
				conn.request(99, "session/request_permission", map[string]any{
					"toolCall": map[string]any{
						"toolCallId": "tc-perm-1",
						"title":      "go test ./...",
						"kind":       "execute",
					},
					"options": []map[string]any{
						{"optionId": "opt-allow", "kind": "allow_once"},
						{"optionId": "opt-deny", "kind": "reject_once"},
					},
				})
				if replyFrame, rok := conn.next(); rok {
					answeredCh <- string(replyFrame.Result)
				}
				conn.reply(frame.ID, map[string]any{"stopReason": "end_turn"})
			}
		}
	}}

	adapter := newTestAdapter(launcher, nil)
	req := openRequest(t.TempDir())
	req.PermissionMode = provider.PermissionAsk
	opened, err := adapter.OpenSession(context.Background(), req)
	if err != nil {
		t.Fatalf("OpenSession(PermissionAsk): %v", err)
	}
	sess := opened.Session
	defer sess.Close(context.Background(), provider.CloseSessionRequest{RequestID: "close-1", Session: sess.Ref(), Policy: provider.CloseInterruptThenClose})

	stream, err := sess.Events(context.Background(), provider.EventCursor{})
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	defer stream.Close()

	_, err = sess.StartTurn(context.Background(), provider.StartTurnRequest{
		RequestID:      "turn-req-1",
		Session:        sess.Ref(),
		Assignment:     req.Assignment,
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
		Input:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "run tests"}},
	})
	if err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		ev, rerr := stream.Receive(ctx)
		if rerr != nil {
			t.Fatalf("Receive before permission event: %v", rerr)
		}
		if permEv, ok := ev.Body().(provider.PermissionRequestedEvent); ok {
			if permEv.PermissionID != "tc-perm-1" || permEv.Scope.Kind != provider.PermissionScopeProcess {
				t.Fatalf("unexpected PermissionRequestedEvent: %+v", permEv)
			}
			if _, perr := sess.RespondPermission(ctx, provider.PermissionResponse{
				RequestID:    "resp-1",
				Session:      sess.Ref(),
				PermissionID: permEv.PermissionID,
				Decision:     provider.PermissionAllowOnce,
			}); perr != nil {
				t.Fatalf("RespondPermission: %v", perr)
			}
			break
		}
	}

	select {
	case raw := <-answeredCh:
		var got struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("unmarshal reply: %v (raw=%s)", err, raw)
		}
		if got.Outcome.Outcome != "selected" || got.Outcome.OptionID != "opt-allow" {
			t.Fatalf("expected selected opt-allow, got %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for agent to receive permission response")
	}
}

func TestDescribePermissionNamesWhatIsTouched(t *testing.T) {
	tests := []struct {
		name, title, rawInput string
		locations             []toolLocation
		resource, rationale   string
	}{
		{"recorded fx edit", "file_mutation", `{"path":"denied.txt","content":"x"}`, nil, "denied.txt", "file_mutation"},
		{"command", "Running tests", `{"command":"go test ./..."}`, nil, "go test ./...", "Running tests"},
		{"command as argv", "Run", `{"command":["git","push"]}`, nil, "git push", "Run"},
		{"locations", "Edit", ``, []toolLocation{{Path: "/etc/hosts"}, {Path: "/etc/hosts"}}, "/etc/hosts", "Edit"},
		{"unknown input", "deploy_tool", `{"target":"prod"}`, nil, "deploy_tool", `input: {"target":"prod"}`},
		{"title only", "go test ./...", ``, nil, "go test ./...", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resource, rationale := describePermission(tc.title, json.RawMessage(tc.rawInput), tc.locations)
			if resource != tc.resource || rationale != tc.rationale {
				t.Fatalf("got (%q, %q), want (%q, %q)", resource, rationale, tc.resource, tc.rationale)
			}
		})
	}
}

// One session gets two requests for the same tool call and one that a human
// could not allow anyway. Each native request must get its own answer.
func TestPermissionAskAnswersEveryRequest(t *testing.T) {
	replies := make(chan map[string]string, 1)
	request := func(options ...map[string]any) map[string]any {
		return map[string]any{
			"toolCall": map[string]any{"toolCallId": "tc-1", "title": "run", "kind": "execute"},
			"options":  options,
		}
	}
	allow := map[string]any{"optionId": "yes", "kind": "allow_once"}
	reject := map[string]any{"optionId": "no", "kind": "reject_once"}
	launcher := &fakeLauncher{serve: func(conn *agentConn) {
		for {
			frame, ok := conn.next()
			if !ok {
				return
			}
			switch frame.Method {
			case "initialize":
				conn.reply(frame.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}})
			case "session/new":
				conn.reply(frame.ID, map[string]any{"sessionId": "native-ask-2"})
			case "session/prompt":
				conn.request(1, "session/request_permission", request(allow, reject))
				conn.request(2, "session/request_permission", request(allow, reject))
				conn.request(3, "session/request_permission", request(reject))
				got := map[string]string{}
				for len(got) < 3 {
					reply, rok := conn.next()
					if !rok {
						return
					}
					var result struct {
						Outcome struct {
							OptionID string `json:"optionId"`
						} `json:"outcome"`
					}
					_ = json.Unmarshal(reply.Result, &result)
					got[string(reply.ID)] = result.Outcome.OptionID
				}
				replies <- got
				conn.reply(frame.ID, map[string]any{"stopReason": "end_turn"})
			}
		}
	}}
	req := openRequest(t.TempDir())
	req.PermissionMode = provider.PermissionAsk
	opened, err := newTestAdapter(launcher, nil).OpenSession(context.Background(), req)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	sess := opened.Session
	defer sess.Close(context.Background(), provider.CloseSessionRequest{RequestID: "close-1", Session: sess.Ref(), Policy: provider.CloseInterruptThenClose})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := sess.Events(ctx, provider.EventCursor{})
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	defer stream.Close()
	if _, err := sess.StartTurn(ctx, provider.StartTurnRequest{
		RequestID: "turn-req-1", Session: sess.Ref(), Assignment: req.Assignment,
		ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
		Input:          []provider.InputPart{{Kind: provider.InputInstruction, Text: "run"}},
	}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	decisions := []provider.PermissionDecision{provider.PermissionAllowOnce, provider.PermissionDenyOnce}
	for len(decisions) > 0 {
		ev, err := stream.Receive(ctx)
		if err != nil {
			t.Fatalf("Receive: %v", err)
		}
		if asked, ok := ev.Body().(provider.PermissionRequestedEvent); ok {
			if _, err := sess.RespondPermission(ctx, provider.PermissionResponse{Session: sess.Ref(), PermissionID: asked.PermissionID, Decision: decisions[0]}); err != nil {
				t.Fatalf("RespondPermission: %v", err)
			}
			decisions = decisions[1:]
		}
	}
	select {
	case got := <-replies:
		if got["1"] != "yes" || got["2"] != "no" || got["3"] != "no" {
			t.Fatalf("answers = %v", got)
		}
	case <-ctx.Done():
		t.Fatal("the agent did not get all answers")
	}
}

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

package execution

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestEncodeProviderEventRedactsSecretsBeforePersistence(t *testing.T) {
	secret := "ghp_" + strings.Repeat("Z", 36)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	bodies := []provider.EventBody{
		provider.AssistantTextEvent{
			Phase: provider.AssistantFinal,
			Update: provider.TextSegmentUpdate{
				ItemID: "i1", SegmentID: "text", Text: "leaked " + secret, Mode: provider.UpdateSnapshot, Version: 1,
			},
		},
		provider.CommandOutputEvent{
			CommandID: "cmd-1",
			Output:    provider.BoundedText{Text: "token=" + secret},
		},
		provider.ToolCompletedEvent{
			ToolCallID: "tool-1",
			Output:     provider.BoundedText{Text: "found " + secret},
		},
		provider.CommandStartedEvent{
			CommandID: "cmd-2",
			Argv:      []string{"curl", "-H", "Authorization: Bearer " + secret},
			Display:   provider.BoundedText{Text: "curl " + secret},
		},
		provider.ResultCandidateEvent{
			Candidate: provider.ResultCandidate{
				SubmissionID: "sub-1",
				Payload:      json.RawMessage(`{"token": 12345, "secret": "` + secret + `"}`),
			},
		},
		provider.ProtocolWarningEvent{
			Code:                "warn",
			OffendingNativeKind: "token=" + secret,
		},
	}

	for i, body := range bodies {
		ev := mustProviderEvent(t, "turn-1", uint64(i+1), body)
		journalEv, findings, err := EncodeProviderEvent("run-1", "sess-1", ev, redaction.Policy{}, now)
		if err != nil {
			t.Fatalf("case %d: EncodeProviderEvent error = %v", i, err)
		}
		if len(findings) == 0 {
			t.Fatalf("case %d: expected redaction findings", i)
		}
		if !json.Valid(journalEv.Payload) {
			t.Fatalf("case %d: journal payload is not valid JSON: %s", i, journalEv.Payload)
		}
		if strings.Contains(string(journalEv.Payload), secret) || strings.Contains(string(journalEv.Payload), "12345") {
			t.Fatalf("case %d: secret leaked into journal payload: %s", i, journalEv.Payload)
		}
		if !strings.Contains(string(journalEv.Payload), "[REDACTED:") {
			t.Fatalf("case %d: expected redaction placeholder in payload: %s", i, journalEv.Payload)
		}
	}
}

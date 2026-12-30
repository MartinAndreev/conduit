package execution

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/events"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/sessions"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	// EventSessionOpened is appended atomically with the initial sessions.Record.
	EventSessionOpened = "session.opened"
	// EventTurnFinished is appended when turn observation ends.
	EventTurnFinished = "turn.finished"
	// EventSessionClosed is appended after session.Close returns.
	EventSessionClosed = "session.closed"

	// maxJournalToolTextBytes caps tool arguments/outputs and shell command
	// outputs stored in event_journal so reading large source files does not
	// bloat SQLite by tens of kilobytes per call.
	maxJournalToolTextBytes = 2048
)

// shouldJournalProviderEvent filters out high-frequency per-token streaming
// deltas and incremental tool/command output chunks from the durable SQLite
// event_journal. Live UI streaming and final report assembly still observe
// every event before this check; snapshot/final updates and lifecycle events
// continue to be journaled normally.
func shouldJournalProviderEvent(ev provider.ProviderEvent) bool {
	switch body := ev.Body().(type) {
	case provider.AssistantTextEvent:
		return body.Update.Mode != provider.UpdateDelta
	case provider.ReasoningSummaryEvent:
		return body.Update.Mode != provider.UpdateDelta
	case provider.ToolUpdatedEvent, provider.CommandOutputEvent:
		return false
	default:
		return true
	}
}

type sessionOpenedPayload struct {
	SessionID        string                       `json:"session_id"`
	AdapterSessionID string                       `json:"adapter_session_id"`
	ProviderName     string                       `json:"provider_name"`
	AdapterVersion   string                       `json:"adapter_version"`
	HarnessVersion   string                       `json:"harness_version"`
	Model            provider.ModelSelection      `json:"model"`
	ProtectedPaths   provider.ProtectedPathsState `json:"protected_paths"`
	NativeReserve    bool                         `json:"native_reserve_applied"`
}

type turnFinishedPayload struct {
	SessionID         string          `json:"session_id"`
	AdapterTurnID     string          `json:"adapter_turn_id"`
	ReportKind        FinalReportKind `json:"report_kind"`
	TerminalReason    string          `json:"terminal_reason,omitempty"`
	JournalIncomplete bool            `json:"journal_incomplete"`
	EventCount        int             `json:"event_count"`
}

type sessionClosedPayload struct {
	SessionID         string                  `json:"session_id"`
	AdapterSessionID  string                  `json:"adapter_session_id"`
	HandleClosed      bool                    `json:"handle_closed"`
	ExecutionState    provider.ExecutionState `json:"execution_state"`
	ResourcesReleased bool                    `json:"resources_released"`
	CloseError        string                  `json:"close_error,omitempty"`
}

type providerJournalPayload struct {
	Kind           provider.EventKind `json:"kind"`
	EventID        provider.EventID   `json:"event_id,omitempty"`
	AdapterSeq     uint64             `json:"adapter_seq"`
	AdapterTurnID  string             `json:"adapter_turn_id,omitempty"`
	RedactionCount int                `json:"redaction_findings,omitempty"`
	Body           any                `json:"body"`
}

// redactedResultCandidateBody replaces json.RawMessage fields with plain
// redacted strings so masking unquoted JSON values (e.g. {"token": 12345}) can
// never produce invalid JSON that fails json.Marshal.
type redactedResultCandidateBody struct {
	SubmissionID   provider.SubmissionID                     `json:"submission_id"`
	Assignment     provider.Optional[provider.AssignmentRef] `json:"assignment"`
	Source         provider.CandidateSource                  `json:"source"`
	ContractName   string                                    `json:"contract_name,omitempty"`
	ContractVer    string                                    `json:"contract_version,omitempty"`
	ContractSchema string                                    `json:"contract_schema,omitempty"`
	Enforcement    provider.SchemaEnforcement                `json:"enforcement"`
	PayloadText    string                                    `json:"payload_text,omitempty"`
	EvidenceRefs   []provider.EvidenceRef                    `json:"evidence_refs,omitempty"`
	Native         provider.NativeIDs                        `json:"native"`
}

// EncodeLifecycleEvent builds one durable lifecycle journal event.
func EncodeLifecycleEvent(eventID events.EventID, runID events.RunID, kind string, payload any, at time.Time) (events.Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return events.Event{}, fmt.Errorf("encode %s event: %w", kind, err)
	}
	return events.Event{
		ID:             eventID,
		RunID:          runID,
		Kind:           kind,
		PayloadVersion: 1,
		Payload:        raw,
		Provenance:     "app/execution",
		ObservedAt:     at,
	}, nil
}

// EncodeProviderEvent redacts all free-text fields in ev before encoding it
// into a durable events.Event for the run journal (spec 003). Secrets in
// assistant text, reasoning, tool arguments/output, command output, prompts,
// candidate payloads or warnings never reach storage unmasked.
func EncodeProviderEvent(runID events.RunID, sessionID sessions.ID, ev provider.ProviderEvent, redactor redaction.Redactor, fallbackTime time.Time) (events.Event, []redaction.Finding, error) {
	if redactor == nil {
		redactor = redaction.Policy{}
	}
	body, findings := redactProviderBody(ev.Body(), redactor)
	turnID := ""
	if ev.Envelope.Turn.Present {
		turnID = string(ev.Envelope.Turn.Value.AdapterTurnID)
	}
	totalFindings := 0
	for _, f := range findings {
		totalFindings += f.Count
	}
	raw, err := json.Marshal(providerJournalPayload{
		Kind:           ev.Kind(),
		EventID:        ev.Envelope.EventID,
		AdapterSeq:     ev.Envelope.AdapterSeq,
		AdapterTurnID:  turnID,
		RedactionCount: totalFindings,
		Body:           body,
	})
	if err != nil {
		return events.Event{}, nil, fmt.Errorf("encode provider event %s: %w", ev.Kind(), err)
	}
	observedAt := ev.Envelope.ObservedAt
	if observedAt.IsZero() {
		observedAt = fallbackTime
	}
	return events.Event{
		ID:             events.EventID(fmt.Sprintf("session/%s/provider/%d", sessionID, ev.Envelope.AdapterSeq)),
		RunID:          runID,
		Kind:           "provider." + string(ev.Kind()),
		PayloadVersion: 1,
		Payload:        raw,
		Provenance:     "provider",
		ObservedAt:     observedAt,
	}, findings, nil
}

func redactProviderBody(body provider.EventBody, redactor redaction.Redactor) (any, []redaction.Finding) {
	var findings []redaction.Finding
	mask := func(s string) string {
		if s == "" {
			return ""
		}
		res := redactor.Redact(s)
		findings = redaction.MergeFindings(findings, res.Findings)
		return res.Text
	}
	maskBounded := func(b provider.BoundedText) provider.BoundedText {
		b.Text = mask(b.Text)
		return b
	}
	maskCappedBounded := func(b provider.BoundedText) provider.BoundedText {
		b.Text = mask(b.Text)
		return capJournalBoundedText(b, maxJournalToolTextBytes)
	}
	maskSegment := func(u provider.TextSegmentUpdate) provider.TextSegmentUpdate {
		u.Text = mask(u.Text)
		return u
	}

	switch v := body.(type) {
	case provider.SessionStateEvent:
		v.NativeStatus = mask(v.NativeStatus)
		return v, findings
	case provider.TurnStateEvent:
		v.TerminalReason = mask(v.TerminalReason)
		return v, findings
	case provider.AssistantTextEvent:
		v.Update = maskSegment(v.Update)
		return v, findings
	case provider.ReasoningSummaryEvent:
		v.Update = maskSegment(v.Update)
		return v, findings
	case provider.ToolStartedEvent:
		v.Arguments = maskCappedBounded(v.Arguments)
		return v, findings
	case provider.ToolUpdatedEvent:
		v.Output = maskCappedBounded(v.Output)
		return v, findings
	case provider.ToolCompletedEvent:
		v.Output = maskCappedBounded(v.Output)
		return v, findings
	case provider.CommandStartedEvent:
		maskedArgv := make([]string, len(v.Argv))
		for i, arg := range v.Argv {
			maskedArgv[i] = mask(arg)
		}
		v.Argv = maskedArgv
		v.Display = maskCappedBounded(v.Display)
		v.CWD = mask(v.CWD)
		return v, findings
	case provider.CommandOutputEvent:
		v.Output = maskCappedBounded(v.Output)
		return v, findings
	case provider.CommandCompletedEvent:
		v.Output = maskCappedBounded(v.Output)
		return v, findings
	case provider.FileActivityEvent:
		v.NativePath = mask(v.NativePath)
		return v, findings
	case provider.PermissionRequestedEvent:
		v.Scope.Resource = mask(v.Scope.Resource)
		v.Rationale = mask(v.Rationale)
		return v, findings
	case provider.QuestionAskedEvent:
		v.Prompt = mask(v.Prompt)
		choices := make([]provider.QuestionChoice, len(v.Choices))
		for i, c := range v.Choices {
			c.ID = mask(c.ID)
			c.Label = mask(c.Label)
			choices[i] = c
		}
		v.Choices = choices
		return v, findings
	case provider.ResultCandidateEvent:
		c := v.Candidate
		return redactedResultCandidateBody{
			SubmissionID:   c.SubmissionID,
			Assignment:     c.Assignment,
			Source:         c.Source,
			ContractName:   mask(c.Contract.Name),
			ContractVer:    mask(c.Contract.Version),
			ContractSchema: mask(string(c.Contract.Schema)),
			Enforcement:    c.Enforcement,
			PayloadText:    mask(string(c.Payload)),
			EvidenceRefs:   c.EvidenceRefs,
			Native:         c.Native,
		}, findings
	case provider.EventGapEvent:
		v.Cause = mask(v.Cause)
		return v, findings
	case provider.ProtocolWarningEvent:
		v.Detail = maskBounded(v.Detail)
		v.OffendingNativeKind = mask(v.OffendingNativeKind)
		return v, findings
	default:
		return v, findings
	}
}

func capJournalBoundedText(b provider.BoundedText, maxBytes int) provider.BoundedText {
	if maxBytes <= 0 || len(b.Text) <= maxBytes {
		return b
	}
	if !b.OriginalBytes.Present || b.OriginalBytes.Value < uint64(len(b.Text)) {
		b.OriginalBytes = provider.Some(uint64(len(b.Text)))
	}
	cut := maxBytes
	for cut > 0 && (b.Text[cut]&0xC0) == 0x80 {
		cut--
	}
	b.Text = b.Text[:cut]
	b.Truncated = true
	return b
}

package execution

import (
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// FinalReportKind classifies the assembled assistant report of one turn.
type FinalReportKind string

const (
	// ReportFinalPhase: complete report from the last AssistantFinal item on a
	// successfully completed TurnNativeTerminal.
	ReportFinalPhase FinalReportKind = "final_phase"
	// ReportLastAssistantItem: complete report from the last non-commentary
	// assistant item on a successfully completed TurnNativeTerminal when the
	// harness does not distinguish AssistantFinal.
	ReportLastAssistantItem FinalReportKind = "last_assistant_item"
	// ReportSessionIdle: the adapter observed SessionIdleObserved without a
	// native TurnNativeTerminal (e.g. OpenCode). Text is preserved for display,
	// but Complete() is false so post-turn extraction does not treat idle as a
	// proven terminal report (spec 003, Martin 2026-11-27).
	ReportSessionIdle FinalReportKind = "session_idle"
	// ReportIncomplete: an event gap, truncation or delta discontinuity makes
	// the report unsafe to treat as complete.
	ReportIncomplete FinalReportKind = "incomplete"
	// ReportEmpty: the turn completed successfully with no assistant text and
	// no observed gap or truncation.
	ReportEmpty FinalReportKind = "empty"
	// ReportTurnIncomplete: the turn never reached a successful
	// TurnNativeTerminal (e.g. TurnLost, SessionLost, failed/cancelled/max_tokens
	// terminal reason, native turn error, early stream EOF or cancellation).
	ReportTurnIncomplete FinalReportKind = "turn_incomplete"
)

// FinalReportDecision is the pure decision of DecideFinalReport.
type FinalReportDecision struct {
	Kind           FinalReportKind
	Reason         string
	Text           string
	ItemID         provider.ItemID
	TerminalReason string
}

// Complete reports whether the final report is safe for post-turn extraction
// (proposals in 5.1 or audit suggestions in 5.5).
func (d FinalReportDecision) Complete() bool {
	return d.Kind == ReportFinalPhase || d.Kind == ReportLastAssistantItem
}

// HasReply reports whether Text may be shown as the bot's answer. A session that
// went idle proves less than a native turn end, so its text is shown but never
// used for memory extraction. OpenCode ends every turn this way.
func (d FinalReportDecision) HasReply() bool {
	return d.Complete() || (d.Kind == ReportSessionIdle && strings.TrimSpace(d.Text) != "")
}

// FinalReportFacts are the assembled facts of one turn's event stream.
type FinalReportFacts struct {
	TurnTerminal        bool
	TurnLost            bool
	SessionIdleObserved bool
	SessionLost         bool
	NativeTurnErrorSeen bool
	TerminalReason      string
	EventGapSeen        bool
	Items               []AssembledItem
	ResultCandidate     *provider.ResultCandidate
}

// AssembledItem is one assistant message item assembled from its segments.
type AssembledItem struct {
	ItemID     provider.ItemID
	Phase      provider.AssistantPhase
	Text       string
	Incomplete bool
	Reason     string
}

// successfulTerminalReason is the closed whitelist of adapter TerminalReason
// values that prove a turn finished normally rather than failing, cancelling
// or hitting a token/turn limit:
//   - Codex: "completed"
//   - Claude: "success", "completed"
//   - ACP (Antigravity, fx): "end_turn"
func successfulTerminalReason(reason string) bool {
	switch reason {
	case "completed", "end_turn", "success":
		return true
	default:
		return false
	}
}

// DecideFinalReport deterministically chooses the turn's final report from
// assembled stream facts. Only a TurnNativeTerminal with a proven successful
// TerminalReason and no native turn error can produce a Complete report.
// SessionIdleObserved stops observation cleanly as ReportSessionIdle (not
// Complete, per spec 003). Event gaps, truncations or delta discontinuities
// produce ReportIncomplete so downstream extractors never parse partial output.
func DecideFinalReport(f FinalReportFacts) FinalReportDecision {
	selected, hasFinal, found := selectReportItem(f.Items)

	if f.SessionLost || f.TurnLost {
		reason := "turn was lost before reaching native terminal state"
		if f.SessionLost && !f.TurnLost {
			reason = "session was lost before turn reached native terminal state"
		}
		if f.TerminalReason != "" {
			reason += " (" + f.TerminalReason + ")"
		}
		return FinalReportDecision{
			Kind:           ReportTurnIncomplete,
			Reason:         reason,
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}

	if !f.TurnTerminal {
		if f.SessionIdleObserved && !f.NativeTurnErrorSeen {
			if f.EventGapSeen || selected.Incomplete {
				return FinalReportDecision{
					Kind:           ReportIncomplete,
					Reason:         "session reached idle, but its text was only partly observed",
					Text:           selected.Text,
					ItemID:         selected.ItemID,
					TerminalReason: f.TerminalReason,
				}
			}
			return FinalReportDecision{
				Kind:           ReportSessionIdle,
				Reason:         "session reached idle without native turn terminal proof",
				Text:           selected.Text,
				ItemID:         selected.ItemID,
				TerminalReason: f.TerminalReason,
			}
		}
		return FinalReportDecision{
			Kind:           ReportTurnIncomplete,
			Reason:         "turn did not reach native terminal state",
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}

	if f.NativeTurnErrorSeen || !successfulTerminalReason(f.TerminalReason) {
		reason := "turn ended unsuccessfully"
		if f.TerminalReason != "" {
			reason = fmt.Sprintf("turn ended with non-success terminal reason %q", f.TerminalReason)
		} else if f.NativeTurnErrorSeen {
			reason = "turn ended after native turn error"
		}
		return FinalReportDecision{
			Kind:           ReportTurnIncomplete,
			Reason:         reason,
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}

	if f.EventGapSeen {
		return FinalReportDecision{
			Kind:           ReportIncomplete,
			Reason:         "event gap observed during turn; report may be incomplete",
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}
	if !found {
		return FinalReportDecision{
			Kind:           ReportEmpty,
			Reason:         "turn reached native terminal without assistant text",
			TerminalReason: f.TerminalReason,
		}
	}
	if selected.Incomplete {
		reason := selected.Reason
		if reason == "" {
			reason = "assistant text segment was truncated or inconsistent"
		}
		return FinalReportDecision{
			Kind:           ReportIncomplete,
			Reason:         reason,
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}
	if hasFinal {
		return FinalReportDecision{
			Kind:           ReportFinalPhase,
			Reason:         "assembled complete report from final assistant item",
			Text:           selected.Text,
			ItemID:         selected.ItemID,
			TerminalReason: f.TerminalReason,
		}
	}
	return FinalReportDecision{
		Kind:           ReportLastAssistantItem,
		Reason:         "assembled complete report from last non-commentary assistant item",
		Text:           selected.Text,
		ItemID:         selected.ItemID,
		TerminalReason: f.TerminalReason,
	}
}

func selectReportItem(items []AssembledItem) (selected AssembledItem, hasFinal bool, found bool) {
	for _, item := range items {
		if item.Phase == provider.AssistantFinal {
			selected, hasFinal, found = item, true, true
		}
	}
	if found {
		return selected, true, true
	}
	for _, item := range items {
		if item.Phase != provider.AssistantCommentary {
			selected, found = item, true
		}
	}
	return selected, false, found
}

// PostTurnExtractionKind decides whether post-turn report extraction (5.1
// proposals or 5.5 audit suggestions) may run on a turn's outcome.
type PostTurnExtractionKind string

const (
	ExtractionRun  PostTurnExtractionKind = "run"
	ExtractionSkip PostTurnExtractionKind = "skip"
)

// PostTurnExtractionDecision is the pure decision of DecidePostTurnExtraction.
type PostTurnExtractionDecision struct {
	Kind   PostTurnExtractionKind
	Reason string
}

// DecidePostTurnExtraction permits extraction only when the turn produced a
// complete report (ReportFinalPhase or ReportLastAssistantItem) with non-empty
// text. Incomplete, idle, empty or failed turns are skipped explicitly.
func DecidePostTurnExtraction(report FinalReportDecision) PostTurnExtractionDecision {
	if !report.Complete() {
		return PostTurnExtractionDecision{
			Kind:   ExtractionSkip,
			Reason: fmt.Sprintf("skipping extraction because final report is %s: %s", report.Kind, report.Reason),
		}
	}
	if strings.TrimSpace(report.Text) == "" {
		return PostTurnExtractionDecision{
			Kind:   ExtractionSkip,
			Reason: "skipping extraction because final report text is empty",
		}
	}
	return PostTurnExtractionDecision{
		Kind:   ExtractionRun,
		Reason: "final report is complete and eligible for extraction",
	}
}

// TextAssembler accumulates ProviderEvent observations for one turn into
// FinalReportFacts while preserving TextSegmentUpdate ordering, snapshot vs
// delta semantics, turn correlation, and truncation/gap detection.
type TextAssembler struct {
	turnID              provider.AdapterTurnID
	itemOrder           []provider.ItemID
	items               map[provider.ItemID]*assembledItemState
	turnTerminal        bool
	turnLost            bool
	sessionIdleObserved bool
	sessionLost         bool
	nativeTurnErrorSeen bool
	terminalReason      string
	eventGapSeen        bool
	resultCandidate     *provider.ResultCandidate
}

type assembledItemState struct {
	id           provider.ItemID
	phase        provider.AssistantPhase
	segmentOrder []provider.SegmentID
	segments     map[provider.SegmentID]*segmentState
}

type segmentState struct {
	text       string
	version    uint64
	hasVersion bool
	truncated  bool
	incomplete bool
	reason     string
}

// NewTextAssembler creates an assembler scoped to turnID (empty accepts all
// turns on the session).
func NewTextAssembler(turnID provider.AdapterTurnID) *TextAssembler {
	return &TextAssembler{
		turnID: turnID,
		items:  make(map[provider.ItemID]*assembledItemState),
	}
}

// Observe ingests one normalized ProviderEvent. Session-scoped signals
// (EventGapEvent, SessionStateEvent) are always observed. Turn-scoped events
// (TurnStateEvent, AssistantTextEvent, ResultCandidateEvent, turn warnings)
// must carry a matching Turn attribution when turnID is set; uncorrelated
// events (Turn.Present == false) are never attributed to the turn.
func (a *TextAssembler) Observe(ev provider.ProviderEvent) {
	switch body := ev.Body().(type) {
	case provider.EventGapEvent:
		a.eventGapSeen = true
		return
	case provider.SessionStateEvent:
		switch body.Current {
		case provider.SessionIdleObserved:
			a.sessionIdleObserved = true
			if a.terminalReason == "" {
				a.terminalReason = body.NativeStatus
			}
		case provider.SessionLost:
			a.sessionLost = true
			if a.terminalReason == "" {
				a.terminalReason = body.NativeStatus
			}
		}
		return
	}

	if a.turnID != "" {
		if !ev.Envelope.Turn.Present || ev.Envelope.Turn.Value.AdapterTurnID != a.turnID {
			return
		}
	}

	switch body := ev.Body().(type) {
	case provider.ProtocolWarningEvent:
		if body.Code == "native_turn_error" || body.Code == "malformed_prompt_response" {
			a.nativeTurnErrorSeen = true
		}
	case provider.TurnStateEvent:
		switch body.Current {
		case provider.TurnNativeTerminal:
			a.turnTerminal = true
			a.terminalReason = body.TerminalReason
		case provider.TurnLost:
			a.turnLost = true
			a.terminalReason = body.TerminalReason
		}
	case provider.ResultCandidateEvent:
		candidate := body.Candidate
		a.resultCandidate = &candidate
	case provider.AssistantTextEvent:
		a.observeText(body)
	}
}

func (a *TextAssembler) observeText(ev provider.AssistantTextEvent) {
	itemID := ev.Update.ItemID
	item, ok := a.items[itemID]
	if !ok {
		item = &assembledItemState{
			id:       itemID,
			phase:    ev.Phase,
			segments: make(map[provider.SegmentID]*segmentState),
		}
		a.items[itemID] = item
		a.itemOrder = append(a.itemOrder, itemID)
	} else if ev.Phase != "" && ev.Phase != provider.AssistantPhaseUnknown {
		item.phase = ev.Phase
	}

	segID := ev.Update.SegmentID
	seg, ok := item.segments[segID]
	if !ok {
		seg = &segmentState{}
		item.segments[segID] = seg
		item.segmentOrder = append(item.segmentOrder, segID)
	}
	applySegmentUpdate(seg, ev.Update)
}

func applySegmentUpdate(seg *segmentState, u provider.TextSegmentUpdate) {
	switch u.Mode {
	case provider.UpdateSnapshot:
		seg.text = u.Text
		seg.version = u.Version
		seg.hasVersion = true
		seg.truncated = u.Truncated
		if u.Truncated {
			seg.incomplete = true
			seg.reason = "assistant text snapshot was truncated"
		} else {
			// A complete later snapshot recovers an earlier truncated segment
			// per provider/events.go.
			seg.incomplete = false
			seg.reason = ""
		}
	case provider.UpdateDelta:
		if seg.truncated || seg.incomplete {
			seg.incomplete = true
			if seg.reason == "" {
				seg.reason = "cannot splice delta over incomplete assistant text segment"
			}
			return
		}
		if u.Truncated {
			seg.truncated = true
			seg.incomplete = true
			seg.reason = "assistant text delta was truncated"
			return
		}
		if seg.hasVersion && u.BaseVersion.Present && u.BaseVersion.Value != seg.version {
			seg.incomplete = true
			seg.reason = "assistant text delta base version mismatch"
			return
		}
		if u.ByteOffset != uint64(len(seg.text)) {
			seg.incomplete = true
			seg.reason = "assistant text delta byte offset mismatch"
			return
		}
		seg.text += u.Text
		seg.version = u.Version
		seg.hasVersion = true
	default:
		seg.incomplete = true
		seg.reason = "unknown assistant text update mode"
	}
}

// Facts builds the current FinalReportFacts snapshot.
func (a *TextAssembler) Facts() FinalReportFacts {
	assembled := make([]AssembledItem, 0, len(a.itemOrder))
	for _, itemID := range a.itemOrder {
		state := a.items[itemID]
		var b strings.Builder
		incomplete := false
		reason := ""
		for _, segID := range state.segmentOrder {
			seg := state.segments[segID]
			b.WriteString(seg.text)
			if seg.incomplete && !incomplete {
				incomplete = true
				reason = seg.reason
			}
		}
		assembled = append(assembled, AssembledItem{
			ItemID:     state.id,
			Phase:      state.phase,
			Text:       b.String(),
			Incomplete: incomplete,
			Reason:     reason,
		})
	}
	return FinalReportFacts{
		TurnTerminal:        a.turnTerminal,
		TurnLost:            a.turnLost,
		SessionIdleObserved: a.sessionIdleObserved,
		SessionLost:         a.sessionLost,
		NativeTurnErrorSeen: a.nativeTurnErrorSeen,
		TerminalReason:      a.terminalReason,
		EventGapSeen:        a.eventGapSeen,
		Items:               assembled,
		ResultCandidate:     a.resultCandidate,
	}
}

// Terminal reports whether stream observation should stop: the turn reached
// TurnNativeTerminal or TurnLost, or the session reported SessionIdleObserved
// or SessionLost.
func (a *TextAssembler) Terminal() bool {
	return a.turnTerminal || a.turnLost || a.sessionIdleObserved || a.sessionLost
}

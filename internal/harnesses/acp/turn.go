package acp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/fileuri"
	"github.com/MartinAndreev/conduit/internal/harnesses/acp/rules"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/adaptererror"
	"github.com/MartinAndreev/conduit/internal/harnesses/internal/boundedtext"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const (
	maxACPImageBytes      = 10 * 1024 * 1024
	maxACPInlineTextBytes = 64 * 1024
)

type embeddedResource struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

type contentBlock struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	Data     string            `json:"data,omitempty"`
	URI      string            `json:"uri,omitempty"`
	Name     string            `json:"name,omitempty"`
	MimeType string            `json:"mimeType,omitempty"`
	Resource *embeddedResource `json:"resource,omitempty"`
}

func promptBlocks(parts []provider.InputPart, promptImage, promptEmbeddedContext bool) ([]contentBlock, error) {
	blocks := make([]contentBlock, 0, len(parts))
	for _, part := range parts {
		switch {
		case part.Kind == provider.InputInstruction || part.Kind == provider.InputContext:
			blocks = append(blocks, contentBlock{Type: "text", Text: part.Text})
		case part.Kind == provider.InputArtifactRef && part.URI != "":
			blocks = append(blocks, encodeArtifactBlock(part, promptImage, promptEmbeddedContext))
		default:
			return nil, adaptererror.New(provider.OperationStartTurn, provider.ErrorCapabilityUnsupported, provider.RemoteEffectNotSent, nil, "input part kind is unsupported")
		}
	}
	if len(blocks) == 0 {
		return nil, adaptererror.New(provider.OperationStartTurn, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, nil, "turn input is empty")
	}
	return blocks, nil
}

func encodeArtifactBlock(part provider.InputPart, promptImage, promptEmbeddedContext bool) contentBlock {
	mediaType := strings.ToLower(strings.TrimSpace(part.MediaType))
	if semi := strings.IndexByte(mediaType, ';'); semi >= 0 {
		mediaType = strings.TrimSpace(mediaType[:semi])
	}
	localPath, ok := localPathFromURI(part.URI)
	if ok {
		switch {
		case promptImage && isSupportedACPImage(mediaType):
			if raw, err := readBoundedLocalFile(localPath, maxACPImageBytes); err == nil {
				return contentBlock{
					Type:     "image",
					MimeType: mediaType,
					Data:     base64.StdEncoding.EncodeToString(raw),
				}
			}
		case promptEmbeddedContext && mediaType == "application/pdf":
			if raw, err := readBoundedLocalFile(localPath, maxACPImageBytes); err == nil {
				return contentBlock{
					Type: "resource",
					Resource: &embeddedResource{
						URI:      part.URI,
						MimeType: "application/pdf",
						Blob:     base64.StdEncoding.EncodeToString(raw),
					},
				}
			}
		case promptEmbeddedContext:
			if raw, err := readBoundedLocalFile(localPath, maxACPInlineTextBytes); err == nil && utf8.Valid(raw) {
				mt := mediaType
				if mt == "" {
					mt = "text/plain"
				}
				return contentBlock{
					Type: "resource",
					Resource: &embeddedResource{
						URI:      part.URI,
						MimeType: mt,
						Text:     string(raw),
					},
				}
			}
		}
	}
	name := part.URI
	if ok {
		if base := filepath.Base(localPath); base != "" && base != "." && base != string(filepath.Separator) {
			name = base
		}
	}
	// Fallback: resource_link is part of every ACP agent's baseline prompt support.
	return contentBlock{Type: "resource_link", URI: part.URI, Name: name, MimeType: part.MediaType}
}

func isSupportedACPImage(mediaType string) bool {
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

func localPathFromURI(rawURI string) (string, bool) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return "", false
	}
	if fileuri.Is(trimmed) {
		return fileuri.ToPath(trimmed)
	}
	if filepath.IsAbs(trimmed) {
		return trimmed, true
	}
	return "", false
}

func readBoundedLocalFile(localPath string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, errors.New("attachment empty or exceeds ACP limit")
	}
	return data, nil
}

// StartTurn sends session/prompt and returns once the request is written. The
// turn stays active until the session/prompt response, which is its native
// terminal; StartTurn does not wait for it.
func (s *session) StartTurn(ctx context.Context, request provider.StartTurnRequest) (provider.StartTurnResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.StartTurnResult{}, adaptererror.Delivery(provider.OperationStartTurn, request.RequestID, false, err)
	}
	actual, err := negotiateResultContract(provider.OperationStartTurn, request.ResultContract)
	if err != nil {
		return provider.StartTurnResult{}, err
	}
	var promptImage, promptEmbedded bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		promptImage = s.promptImage
		promptEmbedded = s.promptEmbeddedContext
		return nil
	})
	blocks, err := promptBlocks(request.Input, promptImage, promptEmbedded)
	if err != nil {
		return provider.StartTurnResult{}, err
	}
	turnID, err := s.config.NewID(s.descriptor.ProviderName + "-turn")
	if err != nil {
		return provider.StartTurnResult{}, adaptererror.New(provider.OperationStartTurn, provider.ErrorProtocolViolation, provider.RemoteEffectNotSent, err, "could not allocate adapter turn ID")
	}
	turn := boundTurn{ref: provider.TurnRef{AdapterTurnID: provider.AdapterTurnID(turnID)}, assignment: request.Assignment}
	native, err := s.reserveTurn(request, turn, actual)
	if err != nil {
		return provider.StartTurnResult{}, err
	}
	params := promptParams{SessionID: native, Prompt: blocks}
	sent, sendErr := s.rpc.send(ctx, "session/prompt", params, func(reply rpcResponse) { s.handlePromptReply(turn, reply) })
	if err := s.settleTurnDispatch(request, turn, sent, sendErr); err != nil {
		return provider.StartTurnResult{}, err
	}
	return provider.StartTurnResult{
		Turn: turn.ref, Assignment: request.Assignment, TargetingStrength: provider.TargetSessionLease,
		ResultEnforcement: actual,
		Native:            provider.NativeIDs{Session: optionalNativeSession(native)},
	}, nil
}

// reserveTurn evaluates eligibility and reserves the turn in one critical
// section, so concurrent starts cannot both send session/prompt.
func (s *session) reserveTurn(request provider.StartTurnRequest, turn boundTurn, actual provider.SchemaEnforcement) (string, error) {
	var native string
	err := lockscope.WithMutexLock(&s.mu, func() error {
		decision := rules.DecideStartTurn(rules.StartTurnFacts{
			SessionMatches:            request.Session == s.ref,
			AssignmentIdentityMatches: request.Assignment.SameIdentity(s.assignment),
			Closing:                   s.closing,
			SessionLost:               s.state == provider.SessionLost,
			SteerReleaseRequested:     request.ReleaseUnresolvedSteer.Present,
			TurnUnresolved:            s.turn != nil,
		})
		switch decision.Kind {
		case rules.StartTurnBindingDiffers, rules.StartTurnOccupied, rules.StartTurnStaleRelease:
			return adaptererror.New(provider.OperationStartTurn, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, decision.Reason)
		case rules.StartTurnUnavailable:
			return adaptererror.New(provider.OperationStartTurn, provider.ErrorSessionLost, provider.RemoteEffectNotSent, nil, decision.Reason)
		}
		s.turn = &turnState{bound: turn, phase: provider.TurnStarting, settled: make(chan struct{})}
		s.assignment = request.Assignment
		s.contract = provider.ResultContractNegotiation{Contract: request.ResultContract, Actual: actual}
		native = s.nativeSession
		return nil
	})
	return native, err
}

// settleTurnDispatch records the dispatch outcome. A proven unsent prompt
// releases the reservation. A written prompt becomes active. A possibly sent
// prompt stays unresolved until its reply or transport loss. The activation
// is published under turnMu before settled closes, so a reply that already
// arrived publishes its terminal only afterwards.
func (s *session) settleTurnDispatch(request provider.StartTurnRequest, turn boundTurn, sent bool, sendErr error) error {
	var settled chan struct{}
	_ = lockscope.WithMutexLock(&s.turnMu, func() error {
		activated := false
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			current := s.turn
			if current == nil || current.bound.ref != turn.ref {
				return nil
			}
			current.dispatchSettled = true
			settled = current.settled
			if !sent {
				s.turn = nil
				return nil
			}
			if sendErr == nil && current.phase == provider.TurnStarting {
				current.phase = provider.TurnActive
				activated = true
			}
			return nil
		})
		s.at(hookBeforeActivation)
		if activated {
			s.emitTurn(turn, provider.TurnStateEvent{Previous: provider.TurnStarting, Current: provider.TurnActive})
		}
		return nil
	})
	if settled != nil {
		close(settled)
	}
	if sendErr != nil {
		return adaptererror.Delivery(provider.OperationStartTurn, request.RequestID, sent, sendErr)
	}
	return nil
}

// handlePromptReply runs on the reader goroutine (or once on transport stop)
// and ends the turn the reply belongs to; a reply for another turn is
// ignored. It first waits until StartTurn settled the dispatch (StartTurn
// never waits on the reader, so this cannot deadlock), then takes the ending
// lease and publishes the terminal under turnMu. The turn keeps occupying the
// session until its terminal events are published.
func (s *session) handlePromptReply(turn boundTurn, reply rpcResponse) {
	s.at(hookPromptReplyReceived)
	var settled chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.turn != nil && s.turn.bound.ref == turn.ref {
			settled = s.turn.settled
		}
		return nil
	})
	if settled == nil {
		return
	}
	<-settled
	_ = lockscope.WithMutexLock(&s.turnMu, func() error {
		if s.continueAfterRefusal(turn, reply) {
			return nil
		}
		var current *turnState
		var previous provider.TurnState
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if s.turn == nil || s.turn.bound.ref != turn.ref || s.turn.ending {
				return nil
			}
			current = s.turn
			current.ending = true
			previous = current.phase
			return nil
		})
		if current == nil {
			return nil
		}
		s.at(hookBeforeTerminal)
		s.finishTurn(turn, previous, reply, current.usage)
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if s.turn == current {
				s.turn = nil
			}
			return nil
		})
		s.at(hookTurnReleased)
		return nil
	})
}

type promptResult struct {
	StopReason string       `json:"stopReason"`
	Usage      *promptUsage `json:"usage"`
}

// promptUsage accepts the ACP field names and fx's reasoningTokens alias.
type promptUsage struct {
	InputTokens       *uint64 `json:"inputTokens"`
	OutputTokens      *uint64 `json:"outputTokens"`
	ThoughtTokens     *uint64 `json:"thoughtTokens"`
	ReasoningTokens   *uint64 `json:"reasoningTokens"`
	CachedReadTokens  *uint64 `json:"cachedReadTokens"`
	CachedWriteTokens *uint64 `json:"cachedWriteTokens"`
}

func decodePromptResult(reply rpcResponse) (promptResult, bool) {
	var result promptResult
	decoded := reply.err == nil && json.Unmarshal(reply.result, &result) == nil
	return result, decoded
}

// finishTurn publishes the native terminal of one turn: usage and warnings
// first, then the turn state. Transport loss reports a lost turn instead.
// earlier is the usage of the turn's prompts before the last one.
func (s *session) finishTurn(turn boundTurn, previous provider.TurnState, reply rpcResponse, earlier *promptUsage) {
	var transportErr *transportError
	var nativeErr *rpcError
	result, decoded := decodePromptResult(reply)
	decision := rules.DecidePromptOutcome(rules.PromptOutcomeFacts{
		TransportStopped: errors.As(reply.err, &transportErr),
		NativeError:      errors.As(reply.err, &nativeErr),
		ResultDecoded:    decoded,
		StopReason:       result.StopReason,
	})
	s.resetTurnObservations()
	switch decision.Kind {
	case rules.PromptTransportLost:
		s.emitTurn(turn, provider.TurnStateEvent{Previous: previous, Current: provider.TurnLost, TerminalReason: "transport_lost"})
		return
	case rules.PromptFailed:
		s.emitTurn(turn, provider.ProtocolWarningEvent{Code: "native_turn_error", Detail: nativeErrorDetail(nativeErr), OffendingNativeKind: "session/prompt"})
		s.emitTurn(turn, provider.TurnStateEvent{Previous: previous, Current: provider.TurnNativeTerminal, TerminalReason: "error"})
		return
	case rules.PromptMalformed:
		s.emitTurn(turn, provider.ProtocolWarningEvent{Code: "malformed_prompt_response", Detail: provider.BoundedText{Text: decision.Reason}, OffendingNativeKind: "session/prompt"})
		s.emitTurn(turn, provider.TurnStateEvent{Previous: previous, Current: provider.TurnNativeTerminal, TerminalReason: "unknown"})
		return
	case rules.PromptCompletedWithWarning:
		s.emitTurn(turn, provider.ProtocolWarningEvent{Code: "native_stop_reason", Detail: boundedtext.String(result.StopReason, maxNativeErrorBytes), OffendingNativeKind: "session/prompt"})
	}
	if usage, ok := s.turnUsage(turn, addPromptUsage(earlier, result.Usage)); ok {
		s.emitTurn(turn, usage)
	}
	s.emitTurn(turn, provider.TurnStateEvent{Previous: previous, Current: provider.TurnNativeTerminal, TerminalReason: result.StopReason})
}

// nativeErrorDetail bounds the JSON-RPC error message and, when present, the
// agent's data.message diagnostic.
func nativeErrorDetail(nativeErr *rpcError) provider.BoundedText {
	if nativeErr == nil {
		return provider.BoundedText{Text: "native error"}
	}
	text := nativeErr.Message
	var data struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(nativeErr.Data, &data) == nil && data.Message != "" {
		text += ": " + data.Message
	}
	return boundedtext.String(text, maxNativeErrorBytes)
}

func (s *session) turnUsage(turn boundTurn, usage *promptUsage) (provider.UsageEvent, bool) {
	if usage == nil {
		return provider.UsageEvent{}, false
	}
	reasoning := usage.ThoughtTokens
	if reasoning == nil {
		reasoning = usage.ReasoningTokens
	}
	counters := provider.UsageCounters{
		InputTokens: optionalCount(usage.InputTokens), OutputTokens: optionalCount(usage.OutputTokens),
		ReasoningTokens: optionalCount(reasoning), CacheReadTokens: optionalCount(usage.CachedReadTokens),
		CacheWriteTokens: optionalCount(usage.CachedWriteTokens),
	}
	if !counters.InputTokens.Present && !counters.OutputTokens.Present && !counters.ReasoningTokens.Present &&
		!counters.CacheReadTokens.Present && !counters.CacheWriteTokens.Present {
		return provider.UsageEvent{}, false
	}
	var model provider.ModelSelection
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		model = s.model
		return nil
	})
	return provider.UsageEvent{
		Scope: provider.UsagePrimaryTurn, ScopeID: string(turn.ref.AdapterTurnID),
		Measurement: provider.UsageCumulativeSnapshot, Model: model, Counters: counters,
	}, true
}

func optionalCount(value *uint64) provider.Optional[uint64] {
	if value == nil {
		return provider.None[uint64]()
	}
	return provider.Some(*value)
}

// InterruptTurn sends the session/cancel notification. Its receipt only says
// the notification was written; the turn ends with the session/prompt reply.
func (s *session) InterruptTurn(ctx context.Context, request provider.InterruptRequest) (provider.InterruptResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.InterruptResult{}, adaptererror.Delivery(provider.OperationInterruptTurn, request.RequestID, false, err)
	}
	var native string
	err := lockscope.WithMutexLock(&s.mu, func() error {
		decision := rules.DecideInterrupt(rules.InterruptFacts{
			SessionMatches:    request.Session == s.ref,
			AssignmentMatches: request.Assignment == s.assignment,
			ActiveTurn:        s.turn != nil && !s.turn.ending,
			ActiveTurnMatches: s.turn != nil && s.turn.bound.ref == request.ExpectedActiveTurn,
		})
		if decision.Kind != rules.InterruptAllowed {
			return adaptererror.New(provider.OperationInterruptTurn, provider.ErrorStaleBinding, provider.RemoteEffectNotSent, nil, decision.Reason)
		}
		s.turn.interrupting = true
		native = s.nativeSession
		return nil
	})
	if err != nil {
		return provider.InterruptResult{}, err
	}
	sent, err := s.sendCancel(ctx, native)
	if err != nil {
		return provider.InterruptResult{}, adaptererror.Delivery(provider.OperationInterruptTurn, request.RequestID, sent, err)
	}
	s.markInterruptRequested(request.ExpectedActiveTurn)
	return provider.InterruptResult{
		StopOutcome: provider.StopUnknown, ObservedUsability: provider.SessionUsabilityUnknown,
		Quiescence: provider.QuiescenceUnknown,
	}, nil
}

func (s *session) sendCancel(ctx context.Context, native string) (bool, error) {
	return s.rpc.notify(ctx, "session/cancel", struct {
		SessionID string `json:"sessionId"`
	}{SessionID: native})
}

// markInterruptRequested records the cancel for a turn that is still
// unresolved; a turn already ending is left alone. turnMu keeps the mark and
// its event ordered against activation and terminal publication.
func (s *session) markInterruptRequested(turn provider.TurnRef) {
	_ = lockscope.WithMutexLock(&s.turnMu, func() error {
		var bound boundTurn
		var previous provider.TurnState
		marked := false
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			current := s.turn
			if current == nil || current.bound.ref != turn || current.ending || current.phase == provider.TurnInterruptRequested {
				return nil
			}
			previous = current.phase
			current.phase = provider.TurnInterruptRequested
			bound = current.bound
			marked = true
			return nil
		})
		if marked {
			s.emitTurn(bound, provider.TurnStateEvent{Previous: previous, Current: provider.TurnInterruptRequested})
		}
		return nil
	})
}

package acp

import (
	"context"

	"github.com/MartinAndreev/conduit/internal/harnesses/acp/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// refusalPrompt is what the model reads after an agent dropped its turn
// because of a refused permission.
const refusalPrompt = "Conduit refused your last action, because you have no permission for it here. " +
	"Do not repeat it and do not look for a way around it. " +
	"Go on without it, and answer the user. Say what you could not do, if it matters."

type promptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []contentBlock `json:"prompt"`
}

// noteRefusal records that the active turn was refused a permission.
func (s *session) noteRefusal() { s.setRefused(true) }

// noteModelOutput records that the model went on after a refusal.
func (s *session) noteModelOutput() { s.setRefused(false) }

func (s *session) setRefused(refused bool) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.turn != nil {
			s.turn.refused = refused
		}
		return nil
	})
}

// continueAfterRefusal prompts the model again when the agent ended the turn
// because of a refused permission (rules.DecideContinuation), and reports
// whether the turn goes on. The caller holds turnMu.
func (s *session) continueAfterRefusal(turn boundTurn, reply rpcResponse) bool {
	result, decoded := decodePromptResult(reply)
	var native string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		current := s.turn
		if current == nil || current.bound.ref != turn.ref || current.ending {
			return nil
		}
		decision := rules.DecideContinuation(rules.ContinuationFacts{
			RefusalEndsTurn: s.descriptor.RefusalEndsTurn,
			EndedNormally:   decoded && result.StopReason == "end_turn",
			Refused:         current.refused,
			Interrupted:     current.interrupting || current.phase != provider.TurnActive || s.closing,
			Continuations:   current.continuations,
		})
		if decision.Kind != rules.ContinueTurn {
			return nil
		}
		current.refused = false
		current.continuations++
		native = s.nativeSession
		return nil
	})
	if native == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.config.StopGrace)
	defer cancel()
	params := promptParams{SessionID: native, Prompt: []contentBlock{{Type: "text", Text: refusalPrompt}}}
	// An error after the prompt was queued is followed by its own reply or by
	// the transport stop, and either one ends the turn.
	sent, _ := s.rpc.send(ctx, "session/prompt", params, func(next rpcResponse) { s.handlePromptReply(turn, next) })
	if !sent {
		return false
	}
	interrupting := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.turn != nil && s.turn.bound.ref == turn.ref {
			s.turn.usage = addPromptUsage(s.turn.usage, result.Usage)
			interrupting = s.turn.interrupting
		}
		return nil
	})
	if interrupting {
		// That cancel may have reached the agent before this prompt did.
		_, _ = s.sendCancel(ctx, native)
	}
	return true
}

func addPromptUsage(a, b *promptUsage) *promptUsage {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &promptUsage{
		InputTokens:       addCount(a.InputTokens, b.InputTokens),
		OutputTokens:      addCount(a.OutputTokens, b.OutputTokens),
		ThoughtTokens:     addCount(a.ThoughtTokens, b.ThoughtTokens),
		ReasoningTokens:   addCount(a.ReasoningTokens, b.ReasoningTokens),
		CachedReadTokens:  addCount(a.CachedReadTokens, b.CachedReadTokens),
		CachedWriteTokens: addCount(a.CachedWriteTokens, b.CachedWriteTokens),
	}
}

func addCount(a, b *uint64) *uint64 {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	sum := *a + *b
	return &sum
}

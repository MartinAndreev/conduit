package rules

import (
	"fmt"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

// HopTriggerKind identifies how a bot-to-bot hop was initiated.
type HopTriggerKind string

const (
	// HopTriggerMCPAskBot is an explicit structured conduit_ask_bot MCP call.
	HopTriggerMCPAskBot HopTriggerKind = "mcp_ask_bot"
	// HopTriggerMention is an explicit @bot/@group mention inside a bot's reply.
	HopTriggerMention HopTriggerKind = "mention"
)

// ValidHopTriggerKind reports whether k is a supported bot-to-bot hop trigger.
func ValidHopTriggerKind(k HopTriggerKind) bool {
	return k == HopTriggerMCPAskBot || k == HopTriggerMention
}

// BotHopDecisionKind classifies the outcome of DecideBotHop.
type BotHopDecisionKind string

const (
	// HopAllowed permits dispatching the target bot and increments consecutive hops.
	HopAllowed BotHopDecisionKind = "allowed"
	// HopPauseLimitReached indicates consecutive bot hops reached or exceeded
	// MaxBotHops; the procedure MUST auto-pause the thread and notify the user.
	HopPauseLimitReached BotHopDecisionKind = "pause_limit_reached"
	// HopBlockedPaused indicates the thread or daemon is already paused.
	HopBlockedPaused BotHopDecisionKind = "blocked_paused"
	// HopBlockedConcurrency indicates the per-thread or global active-bot
	// concurrency limit is currently saturated.
	HopBlockedConcurrency BotHopDecisionKind = "blocked_concurrency"
	// HopDeniedDM indicates bot-to-bot hops are forbidden in 1:1 Private DM modes.
	HopDeniedDM BotHopDecisionKind = "denied_dm"
	// HopDeniedSelf indicates a bot attempted to hop to itself.
	HopDeniedSelf BotHopDecisionKind = "denied_self"
	// HopInvalidFacts indicates missing or invalid facts.
	HopInvalidFacts BotHopDecisionKind = "invalid_facts"
)

// BotHopFacts supplies all explicit facts needed by DecideBotHop.
type BotHopFacts struct {
	Mode                   ConversationMode
	Trigger                HopTriggerKind
	FromBotID              botsrules.BotID
	TargetBotID            botsrules.BotID
	CurrentConsecutiveHops int
	MaxBotHops             int
	ThreadPaused           bool
	GlobalPaused           bool
	ThreadActiveBots       int
	MaxConcurrentPerThread int
	GlobalActiveBots       int
	MaxConcurrentGlobal    int
}

// BotHopDecision is the deterministic result of DecideBotHop.
type BotHopDecision struct {
	Kind            BotHopDecisionKind `json:"kind"`
	Reason          string             `json:"reason"`
	NextHopCount    int                `json:"next_hop_count"`
	EffectiveLimit  int                `json:"effective_limit"`
	ShouldAutoPause bool               `json:"should_auto_pause,omitempty"`
}

// DecideBotHop evaluates whether a bot-to-bot hop is allowed under the loop
// guard (hop limit, pause state, DM isolation, self-hop, and concurrency bounds).
//
// Precedence:
//  1. Fact validity
//  2. Mode isolation (Private DM forbids bot-to-bot hops)
//  3. Self-hop prohibition
//  4. Pause state (global before thread)
//  5. Consecutive hop limit (triggers auto-pause when reached)
//  6. Active-bot concurrency bounds (per-thread and global)
func DecideBotHop(f BotHopFacts) BotHopDecision {
	if !ValidConversationMode(f.Mode) {
		return BotHopDecision{
			Kind:   HopInvalidFacts,
			Reason: fmt.Sprintf("invalid conversation mode %q", f.Mode),
		}
	}
	if !ValidHopTriggerKind(f.Trigger) {
		return BotHopDecision{
			Kind:   HopInvalidFacts,
			Reason: fmt.Sprintf("invalid hop trigger kind %q", f.Trigger),
		}
	}
	fromID, okFrom := botsrules.NormalizeBotID(string(f.FromBotID))
	targetID, okTarget := botsrules.NormalizeBotID(string(f.TargetBotID))
	if !okFrom || !okTarget {
		return BotHopDecision{
			Kind:   HopInvalidFacts,
			Reason: "from_bot_id and target_bot_id must be valid bot identifiers",
		}
	}
	if f.CurrentConsecutiveHops < 0 || f.ThreadActiveBots < 0 || f.GlobalActiveBots < 0 {
		return BotHopDecision{
			Kind:   HopInvalidFacts,
			Reason: "hop and active-bot counts must be non-negative",
		}
	}

	if f.Mode.IsPrivateDM() {
		return BotHopDecision{
			Kind:   HopDeniedDM,
			Reason: fmt.Sprintf("bot-to-bot hops are forbidden in %s conversations", f.Mode),
		}
	}
	if fromID == targetID {
		return BotHopDecision{
			Kind:   HopDeniedSelf,
			Reason: fmt.Sprintf("bot @%s cannot invoke itself in a bot-to-bot hop", fromID),
		}
	}
	if f.GlobalPaused {
		return BotHopDecision{
			Kind:   HopBlockedPaused,
			Reason: "global pause is active; bot-to-bot hops are blocked",
		}
	}
	if f.ThreadPaused {
		return BotHopDecision{
			Kind:   HopBlockedPaused,
			Reason: "thread is paused; bot-to-bot hops are blocked until resumed by human",
		}
	}

	maxHops := f.MaxBotHops
	if maxHops <= 0 {
		maxHops = DefaultMaxBotHops
	}
	if maxHops > MaxConfiguredBotHops {
		maxHops = MaxConfiguredBotHops
	}
	if f.CurrentConsecutiveHops >= maxHops {
		return BotHopDecision{
			Kind:            HopPauseLimitReached,
			Reason:          fmt.Sprintf("bot-to-bot hop limit reached (%d/%d consecutive hops without human intervention); auto-pausing thread", f.CurrentConsecutiveHops, maxHops),
			NextHopCount:    f.CurrentConsecutiveHops,
			EffectiveLimit:  maxHops,
			ShouldAutoPause: true,
		}
	}

	maxThread := f.MaxConcurrentPerThread
	if maxThread <= 0 {
		maxThread = DefaultMaxConcurrentPerThread
	}
	if f.ThreadActiveBots >= maxThread {
		return BotHopDecision{
			Kind:           HopBlockedConcurrency,
			Reason:         fmt.Sprintf("thread concurrency limit reached (%d/%d active bots)", f.ThreadActiveBots, maxThread),
			NextHopCount:   f.CurrentConsecutiveHops,
			EffectiveLimit: maxHops,
		}
	}

	maxGlobal := f.MaxConcurrentGlobal
	if maxGlobal <= 0 {
		maxGlobal = DefaultMaxConcurrentGlobal
	}
	if f.GlobalActiveBots >= maxGlobal {
		return BotHopDecision{
			Kind:           HopBlockedConcurrency,
			Reason:         fmt.Sprintf("global concurrency limit reached (%d/%d active bots)", f.GlobalActiveBots, maxGlobal),
			NextHopCount:   f.CurrentConsecutiveHops,
			EffectiveLimit: maxHops,
		}
	}

	return BotHopDecision{
		Kind:           HopAllowed,
		Reason:         fmt.Sprintf("bot-to-bot hop %d/%d allowed (%s -> @%s via %s)", f.CurrentConsecutiveHops+1, maxHops, fromID.Handle(), targetID, f.Trigger),
		NextHopCount:   f.CurrentConsecutiveHops + 1,
		EffectiveLimit: maxHops,
	}
}

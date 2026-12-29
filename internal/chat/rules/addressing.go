package rules

import (
	"fmt"
	"slices"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

// DefaultAddressingDecisionKind classifies the outcome of DecideDefaultAddressing.
type DefaultAddressingDecisionKind string

const (
	// AddressingAsConfigured applies the configured mode unchanged.
	AddressingAsConfigured DefaultAddressingDecisionKind = "as_configured"
	// AddressingBotMissing falls back to all: no default bot is chosen, or it is
	// unknown or disabled.
	AddressingBotMissing DefaultAddressingDecisionKind = "bot_missing"
	// AddressingBotNotMember falls back to all: the default bot is not in the chat.
	AddressingBotNotMember DefaultAddressingDecisionKind = "bot_not_member"
)

// DefaultAddressingFacts are the inputs of DecideDefaultAddressing. An empty
// Members list means the chat does not restrict its members.
type DefaultAddressingFacts struct {
	Mode    DefaultAddressingMode
	BotID   botsrules.BotID
	Members []botsrules.BotID
	Known   map[botsrules.BotID]BotRoutingInfo
}

// DefaultAddressingDecision is the addressing that applies to a message without
// an @mention. BotID is set only when the mode is default_bot.
type DefaultAddressingDecision struct {
	Kind   DefaultAddressingDecisionKind
	Reason string
	Mode   DefaultAddressingMode
	BotID  botsrules.BotID
}

// DecideDefaultAddressing decides who answers a group message without an
// @mention. An unusable default bot is never replaced with another bot.
func DecideDefaultAddressing(f DefaultAddressingFacts) DefaultAddressingDecision {
	if f.Mode != DefaultAddressBot {
		return DefaultAddressingDecision{Kind: AddressingAsConfigured, Reason: fmt.Sprintf("default addressing is %s", f.Mode), Mode: f.Mode}
	}
	bid, ok := botsrules.NormalizeBotID(string(f.BotID))
	if !ok || !f.Known[bid].Enabled {
		return DefaultAddressingDecision{
			Kind:   AddressingBotMissing,
			Reason: fmt.Sprintf("default bot %q is missing or disabled; falling back to all", f.BotID),
			Mode:   DefaultAddressAll,
		}
	}
	isMember := func(member botsrules.BotID) bool {
		id, valid := botsrules.NormalizeBotID(string(member))
		return valid && id == bid
	}
	if len(f.Members) > 0 && !slices.ContainsFunc(f.Members, isMember) {
		return DefaultAddressingDecision{
			Kind:   AddressingBotNotMember,
			Reason: fmt.Sprintf("default bot @%s is not in this chat; falling back to all", bid),
			Mode:   DefaultAddressAll,
		}
	}
	return DefaultAddressingDecision{
		Kind:   AddressingAsConfigured,
		Reason: fmt.Sprintf("routed to configured default bot @%s", bid),
		Mode:   DefaultAddressBot,
		BotID:  bid,
	}
}

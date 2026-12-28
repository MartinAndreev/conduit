package rules

import (
	"slices"
	"strings"
	"testing"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

func TestDecideDefaultAddressing(t *testing.T) {
	known := map[botsrules.BotID]BotRoutingInfo{
		"assistant": {Enabled: true},
		"coder":     {Enabled: true},
		"retired":   {Enabled: false},
	}
	for _, tc := range []struct {
		name     string
		mode     DefaultAddressingMode
		bot      botsrules.BotID
		members  []botsrules.BotID
		wantKind DefaultAddressingDecisionKind
		wantMode DefaultAddressingMode
		wantBot  botsrules.BotID
	}{
		{"all stays all", DefaultAddressAll, "", nil, AddressingAsConfigured, DefaultAddressAll, ""},
		{"explicit stays explicit", DefaultAddressExplicit, "ghost", nil, AddressingAsConfigured, DefaultAddressExplicit, ""},
		{"member default bot", DefaultAddressBot, "assistant", []botsrules.BotID{"coder", "assistant"}, AddressingAsConfigured, DefaultAddressBot, "assistant"},
		{"unrestricted chat", DefaultAddressBot, "assistant", nil, AddressingAsConfigured, DefaultAddressBot, "assistant"},
		{"no bot chosen", DefaultAddressBot, "", nil, AddressingBotMissing, DefaultAddressAll, ""},
		{"unknown bot", DefaultAddressBot, "ghost", nil, AddressingBotMissing, DefaultAddressAll, ""},
		{"disabled bot", DefaultAddressBot, "retired", nil, AddressingBotMissing, DefaultAddressAll, ""},
		{"not a member", DefaultAddressBot, "assistant", []botsrules.BotID{"coder"}, AddressingBotNotMember, DefaultAddressAll, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideDefaultAddressing(DefaultAddressingFacts{Mode: tc.mode, BotID: tc.bot, Members: tc.members, Known: known})
			if got.Kind != tc.wantKind || got.Mode != tc.wantMode || got.BotID != tc.wantBot || got.Reason == "" {
				t.Fatalf("decision = %+v", got)
			}
		})
	}
}

func TestRoutingFallsBackToAllForUnusableDefaultBot(t *testing.T) {
	got := DecideMessageRouting(MessageRoutingFacts{
		Mode:             ModeGroup,
		AuthorKind:       AuthorHuman,
		Text:             "status?",
		DefaultMode:      DefaultAddressBot,
		DefaultBotID:     "assistant",
		ActiveThreadBots: []botsrules.BotID{"coder", "reviewer"},
		KnownBots: map[botsrules.BotID]BotRoutingInfo{
			"assistant": {Enabled: true},
			"coder":     {Enabled: true},
			"reviewer":  {Enabled: true},
		},
	})
	if got.Kind != RoutingDeliver || !slices.Equal(got.Targets, []botsrules.BotID{"coder", "reviewer"}) || !strings.Contains(got.Reason, "not in this chat") {
		t.Fatalf("decision = %+v", got)
	}
}

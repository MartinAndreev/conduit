package rules

import (
	"fmt"
	"slices"
	"strings"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

// RoutingDecisionKind classifies the outcome of DecideMessageRouting.
type RoutingDecisionKind string

const (
	// RoutingDeliver indicates one or more target bots should be woken.
	RoutingDeliver RoutingDecisionKind = "deliver"
	// RoutingNoTargets indicates the message is valid and should be recorded,
	// but no bot turns should be dispatched (e.g. explicit_only with no mentions,
	// or a bot message with no @mentions).
	RoutingNoTargets RoutingDecisionKind = "no_targets"
	// RoutingBlockedPaused indicates delivery is suppressed because either the
	// thread or the daemon globally is paused.
	RoutingBlockedPaused RoutingDecisionKind = "blocked_paused"
	// RoutingUnknownTarget indicates explicit @mentions were supplied but none
	// resolved to a known enabled bot or group.
	RoutingUnknownTarget RoutingDecisionKind = "unknown_target"
	// RoutingInvalidFacts indicates missing or inconsistent routing inputs.
	RoutingInvalidFacts RoutingDecisionKind = "invalid_facts"
)

// BotRoutingInfo captures the minimal eligibility facts for one known bot.
type BotRoutingInfo struct {
	Enabled bool
}

// MessageRoutingFacts provides all explicit facts for DecideMessageRouting.
type MessageRoutingFacts struct {
	Mode             ConversationMode
	AuthorKind       AuthorKind
	AuthorBotID      botsrules.BotID
	DMTargetBotID    botsrules.BotID
	Text             string
	ExplicitTargets  []string
	DefaultMode      DefaultAddressingMode
	DefaultBotID     botsrules.BotID
	ActiveThreadBots []botsrules.BotID
	KnownBots        map[botsrules.BotID]BotRoutingInfo
	Groups           map[botsrules.GroupID][]botsrules.BotID
	ThreadPaused     bool
	GlobalPaused     bool
}

// MessageRoutingDecision is the deterministic result of DecideMessageRouting.
type MessageRoutingDecision struct {
	Kind            RoutingDecisionKind `json:"kind"`
	Reason          string              `json:"reason"`
	Targets         []botsrules.BotID   `json:"targets,omitempty"`
	UnknownMentions []string            `json:"unknown_mentions,omitempty"`
	SkippedDisabled []botsrules.BotID   `json:"skipped_disabled,omitempty"`
	UsedDefault     bool                `json:"used_default,omitempty"`
}

// ParseMentions extracts normalized mention tokens (without leading '@',
// preserving order and deduplicating) from chat message text. Mentions inside
// fenced code blocks, inline code spans, or Markdown blockquotes ('> ...'), as
// well as email addresses (e.g. "alice@example.com"), are ignored.
func ParseMentions(text string) []string {
	var out []string
	seen := make(map[string]struct{})
	inFence := false
	inInline := false

	lines := strings.Split(text, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			inInline = false
			continue
		}
		if inFence || strings.HasPrefix(trimmed, ">") {
			continue
		}
		for i := 0; i < len(line); i++ {
			c := line[i]
			if c == '`' {
				inInline = !inInline
				continue
			}
			if inInline || c != '@' {
				continue
			}
			if i > 0 && !isMentionPrefixBoundary(line[i-1]) {
				continue
			}
			start := i + 1
			end := start
			for end < len(line) && isMentionBodyChar(line[end]) {
				end++
			}
			if end == start {
				continue
			}
			// Reject email-like domains such as @foo.bar when followed directly by '.' + alnum.
			if end < len(line) && line[end] == '.' && end+1 < len(line) && isASCIIAlphaNum(line[end+1]) {
				i = end
				continue
			}
			slug, ok := botsrules.NormalizeSlug(line[start:end])
			if ok {
				if _, dup := seen[slug]; !dup {
					seen[slug] = struct{}{}
					out = append(out, slug)
				}
			}
			i = end - 1
		}
		inInline = false
	}
	return out
}

func isMentionPrefixBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '(', '[', '{', '"', '\'', ',', ';', ':':
		return true
	default:
		return false
	}
}

func isMentionBodyChar(b byte) bool {
	return isASCIIAlphaNum(b) || b == '-' || b == '_'
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// DecideMessageRouting determines which bots (if any) should be woken for a
// chat message in group chat, Thread Private DM, or Global Bot Home Chat.
func DecideMessageRouting(f MessageRoutingFacts) MessageRoutingDecision {
	if !ValidConversationMode(f.Mode) {
		return MessageRoutingDecision{
			Kind:   RoutingInvalidFacts,
			Reason: fmt.Sprintf("invalid conversation mode %q", f.Mode),
		}
	}
	if !ValidAuthorKind(f.AuthorKind) {
		return MessageRoutingDecision{
			Kind:   RoutingInvalidFacts,
			Reason: fmt.Sprintf("invalid author kind %q", f.AuthorKind),
		}
	}
	if f.AuthorKind == AuthorSystem {
		return MessageRoutingDecision{
			Kind:   RoutingNoTargets,
			Reason: "system messages are informational and do not trigger bot turns",
		}
	}
	if f.AuthorKind == AuthorBot {
		if _, ok := botsrules.NormalizeBotID(string(f.AuthorBotID)); !ok {
			return MessageRoutingDecision{
				Kind:   RoutingInvalidFacts,
				Reason: "bot author message requires a valid author_bot_id",
			}
		}
	}

	// Private DM modes (Thread Private DM + Global Bot Home Chat) are strictly 1:1.
	if f.Mode.IsPrivateDM() {
		return decideDMRouting(f)
	}

	// Group chat mode.
	defaultMode := f.DefaultMode
	if defaultMode == "" {
		defaultMode = DefaultAddressAll
	}
	if !ValidDefaultAddressingMode(defaultMode) {
		return MessageRoutingDecision{
			Kind:   RoutingInvalidFacts,
			Reason: fmt.Sprintf("invalid default addressing mode %q", f.DefaultMode),
		}
	}

	if f.GlobalPaused {
		return MessageRoutingDecision{
			Kind:   RoutingBlockedPaused,
			Reason: "global pause is active; bot routing is halted until resumed",
		}
	}
	if f.ThreadPaused {
		return MessageRoutingDecision{
			Kind:   RoutingBlockedPaused,
			Reason: "thread is paused; bot routing is halted until resumed",
		}
	}

	rawMentions := collectMentions(f.ExplicitTargets, f.Text)
	if len(rawMentions) > 0 {
		return resolveExplicitMentions(f, rawMentions)
	}

	// Untargeted bot replies never fan out to default @all (prevents runaway loops).
	if f.AuthorKind == AuthorBot {
		return MessageRoutingDecision{
			Kind:   RoutingNoTargets,
			Reason: "bot message contains no explicit @mentions; no follow-up hop triggered",
		}
	}

	// Untargeted human message: apply configured thread default (spec 016 default: @all).
	switch defaultMode {
	case DefaultAddressExplicit:
		return MessageRoutingDecision{
			Kind:        RoutingNoTargets,
			Reason:      "thread default addressing is explicit_only and message has no @mentions",
			UsedDefault: true,
		}
	case DefaultAddressBot:
		bid, ok := botsrules.NormalizeBotID(string(f.DefaultBotID))
		if !ok {
			return MessageRoutingDecision{
				Kind:   RoutingInvalidFacts,
				Reason: "default_bot addressing mode requires a valid default_bot_id",
			}
		}
		info, known := f.KnownBots[bid]
		if !known {
			return MessageRoutingDecision{
				Kind:            RoutingUnknownTarget,
				Reason:          fmt.Sprintf("configured default bot @%s is not known", bid),
				UnknownMentions: []string{string(bid)},
				UsedDefault:     true,
			}
		}
		if !info.Enabled {
			return MessageRoutingDecision{
				Kind:            RoutingNoTargets,
				Reason:          fmt.Sprintf("configured default bot @%s is disabled", bid),
				SkippedDisabled: []botsrules.BotID{bid},
				UsedDefault:     true,
			}
		}
		return MessageRoutingDecision{
			Kind:        RoutingDeliver,
			Reason:      fmt.Sprintf("no @mention supplied; routed to configured default bot @%s", bid),
			Targets:     []botsrules.BotID{bid},
			UsedDefault: true,
		}
	default: // DefaultAddressAll
		targets, skipped := enabledTargets(f.ActiveThreadBots, f.KnownBots, "")
		if len(targets) == 0 {
			return MessageRoutingDecision{
				Kind:            RoutingNoTargets,
				Reason:          "no active enabled bots in thread for default @all routing",
				SkippedDisabled: skipped,
				UsedDefault:     true,
			}
		}
		return MessageRoutingDecision{
			Kind:            RoutingDeliver,
			Reason:          fmt.Sprintf("no @mention supplied; routed to default @all (%d active bot(s))", len(targets)),
			Targets:         targets,
			SkippedDisabled: skipped,
			UsedDefault:     true,
		}
	}
}

func decideDMRouting(f MessageRoutingFacts) MessageRoutingDecision {
	targetID, ok := botsrules.NormalizeBotID(string(f.DMTargetBotID))
	if !ok {
		return MessageRoutingDecision{
			Kind:   RoutingInvalidFacts,
			Reason: "private DM requires a valid dm_target_bot_id",
		}
	}
	if f.AuthorKind == AuthorBot {
		return MessageRoutingDecision{
			Kind:   RoutingNoTargets,
			Reason: "private DM is strictly 1:1; bot replies do not wake other bots",
		}
	}
	if f.GlobalPaused {
		return MessageRoutingDecision{
			Kind:   RoutingBlockedPaused,
			Reason: "global pause is active; DM bot routing is halted until resumed",
		}
	}
	if f.ThreadPaused && f.Mode == ModeThreadDM {
		return MessageRoutingDecision{
			Kind:   RoutingBlockedPaused,
			Reason: "thread is paused; thread Private DM routing is halted until resumed",
		}
	}
	info, known := f.KnownBots[targetID]
	if !known {
		return MessageRoutingDecision{
			Kind:            RoutingUnknownTarget,
			Reason:          fmt.Sprintf("DM target bot @%s is not known", targetID),
			UnknownMentions: []string{string(targetID)},
		}
	}
	if !info.Enabled {
		return MessageRoutingDecision{
			Kind:            RoutingNoTargets,
			Reason:          fmt.Sprintf("DM target bot @%s is disabled", targetID),
			SkippedDisabled: []botsrules.BotID{targetID},
		}
	}
	return MessageRoutingDecision{
		Kind:    RoutingDeliver,
		Reason:  fmt.Sprintf("routed 1:1 %s message strictly to @%s", f.Mode, targetID),
		Targets: []botsrules.BotID{targetID},
	}
}

func collectMentions(explicit []string, text string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		slug, ok := botsrules.NormalizeSlug(raw)
		if !ok {
			return
		}
		if _, dup := seen[slug]; dup {
			return
		}
		seen[slug] = struct{}{}
		out = append(out, slug)
	}
	for _, e := range explicit {
		add(e)
	}
	for _, m := range ParseMentions(text) {
		add(m)
	}
	return out
}

func resolveExplicitMentions(f MessageRoutingFacts, mentions []string) MessageRoutingDecision {
	var exclude botsrules.BotID
	if f.AuthorKind == AuthorBot {
		exclude, _ = botsrules.NormalizeBotID(string(f.AuthorBotID))
	}

	var targets []botsrules.BotID
	var unknown []string
	var skipped []botsrules.BotID

	addBot := func(bid botsrules.BotID) {
		if bid == exclude {
			return
		}
		info, ok := f.KnownBots[bid]
		if !ok {
			return
		}
		if !info.Enabled {
			if !slices.Contains(skipped, bid) {
				skipped = append(skipped, bid)
			}
			return
		}
		if !slices.Contains(targets, bid) {
			targets = append(targets, bid)
		}
	}

	for _, token := range mentions {
		if token == "all" {
			for _, bid := range f.ActiveThreadBots {
				norm, ok := botsrules.NormalizeBotID(string(bid))
				if ok {
					addBot(norm)
				}
			}
			continue
		}
		bid := botsrules.BotID(token)
		if _, isBot := f.KnownBots[bid]; isBot {
			addBot(bid)
			continue
		}
		gid := botsrules.GroupID(token)
		if members, isGroup := f.Groups[gid]; isGroup {
			for _, member := range members {
				norm, ok := botsrules.NormalizeBotID(string(member))
				if ok {
					addBot(norm)
				}
			}
			continue
		}
		unknown = append(unknown, token)
	}

	if len(targets) > 0 {
		reason := fmt.Sprintf("resolved %d explicit target bot(s)", len(targets))
		if len(unknown) > 0 {
			reason = fmt.Sprintf("resolved %d target bot(s); ignored unknown mention(s): %s", len(targets), strings.Join(unknown, ", "))
		}
		return MessageRoutingDecision{
			Kind:            RoutingDeliver,
			Reason:          reason,
			Targets:         targets,
			UnknownMentions: unknown,
			SkippedDisabled: skipped,
		}
	}
	if len(skipped) > 0 {
		return MessageRoutingDecision{
			Kind:            RoutingNoTargets,
			Reason:          "all addressed bot(s) are disabled",
			UnknownMentions: unknown,
			SkippedDisabled: skipped,
		}
	}
	if len(unknown) > 0 {
		return MessageRoutingDecision{
			Kind:            RoutingUnknownTarget,
			Reason:          fmt.Sprintf("unknown mention target(s): %s", strings.Join(unknown, ", ")),
			UnknownMentions: unknown,
		}
	}
	return MessageRoutingDecision{
		Kind:   RoutingNoTargets,
		Reason: "mentions resolved to no eligible bots (self-mention or empty group)",
	}
}

func enabledTargets(candidates []botsrules.BotID, known map[botsrules.BotID]BotRoutingInfo, exclude botsrules.BotID) (targets []botsrules.BotID, skipped []botsrules.BotID) {
	for _, raw := range candidates {
		bid, ok := botsrules.NormalizeBotID(string(raw))
		if !ok || bid == exclude {
			continue
		}
		info, exists := known[bid]
		if !exists {
			continue
		}
		if !info.Enabled {
			if !slices.Contains(skipped, bid) {
				skipped = append(skipped, bid)
			}
			continue
		}
		if !slices.Contains(targets, bid) {
			targets = append(targets, bid)
		}
	}
	return targets, skipped
}

// Package rules owns pure, deterministic business and security policy rules
// for Conduit bot profiles, .conduit/ repo trust gating, 2-layer Bot Memory
// updates, local harness/model tier mapping, and profile merging.
// It performs no I/O, acquires no locks, and imports no parent or infra packages.
package rules

import (
	"slices"
	"strings"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// BotID uniquely identifies a bot without a leading '@' (e.g. "architect").
type BotID string

// Handle returns the user-facing @-mention handle for the bot.
func (id BotID) Handle() string {
	if id == "" {
		return ""
	}
	return "@" + string(id)
}

// SkillID uniquely identifies a SKILL.md skill (e.g. "architect-researcher").
type SkillID string

// GroupID uniquely identifies a bot group without a leading '@' (e.g. "dev-squad").
type GroupID string

// Handle returns the user-facing @-mention handle for the group.
func (id GroupID) Handle() string {
	if id == "" {
		return ""
	}
	return "@" + string(id)
}

// ModelTier names a portable, harness-agnostic capability tier recommended by a
// shared repo bot definition. Concrete harness/model choices stay local.
type ModelTier string

const (
	TierFast      ModelTier = "fast"
	TierBalanced  ModelTier = "balanced"
	TierReasoning ModelTier = "reasoning"
)

// ModelTiers returns all supported model tiers in canonical order.
func ModelTiers() []ModelTier {
	return []ModelTier{TierFast, TierBalanced, TierReasoning}
}

// ValidModelTier reports whether t is a supported model tier.
func ValidModelTier(t ModelTier) bool {
	return slices.Contains(ModelTiers(), t)
}

// ProfileSource identifies the origin layer of a bot, skill, or group definition.
type ProfileSource string

const (
	SourceBuiltin ProfileSource = "builtin"
	SourceUser    ProfileSource = "user"
	SourceRepo    ProfileSource = "repo"
)

// ValidProfileSource reports whether s is a supported profile source.
func ValidProfileSource(s ProfileSource) bool {
	return s == SourceBuiltin || s == SourceUser || s == SourceRepo
}

// MemoryScope distinguishes the two local Bot Memory layers.
type MemoryScope string

const (
	MemoryScopeGlobal  MemoryScope = "global"
	MemoryScopeProject MemoryScope = "project"
)

// MemoryScopes returns all supported Bot Memory scopes in canonical order.
func MemoryScopes() []MemoryScope {
	return []MemoryScope{MemoryScopeGlobal, MemoryScopeProject}
}

// ValidMemoryScope reports whether s is a supported Bot Memory scope.
func ValidMemoryScope(s MemoryScope) bool {
	return s == MemoryScopeGlobal || s == MemoryScopeProject
}

// MemoryActor identifies who authored a Bot Memory revision.
type MemoryActor string

const (
	MemoryActorHuman         MemoryActor = "human"
	MemoryActorBot           MemoryActor = "bot"
	MemoryActorHumanExternal MemoryActor = "human_external"
)

// MemoryActors returns all supported Bot Memory actors in canonical order.
func MemoryActors() []MemoryActor {
	return []MemoryActor{MemoryActorHuman, MemoryActorBot, MemoryActorHumanExternal}
}

// ValidMemoryActor reports whether a is a recognized Bot Memory actor.
func ValidMemoryActor(a MemoryActor) bool {
	return slices.Contains(MemoryActors(), a)
}

// TrustStatus is the persisted human decision for a repository's .conduit/ manifest.
type TrustStatus string

const (
	TrustStatusUntrusted TrustStatus = "untrusted"
	TrustStatusTrusted   TrustStatus = "trusted"
	TrustStatusRevoked   TrustStatus = "revoked"
)

// TrustStatuses returns all persisted trust statuses in canonical order.
func TrustStatuses() []TrustStatus {
	return []TrustStatus{TrustStatusUntrusted, TrustStatusTrusted, TrustStatusRevoked}
}

// ValidTrustStatus reports whether s is a recognized trust status.
func ValidTrustStatus(s TrustStatus) bool {
	return slices.Contains(TrustStatuses(), s)
}

// TriggerKind classifies an optional auto-trigger declared on a bot profile.
type TriggerKind string

const (
	TriggerCron       TriggerKind = "cron"
	TriggerFileChange TriggerKind = "file_change"
	TriggerGitEvent   TriggerKind = "git_event"
	TriggerPREvent    TriggerKind = "pr_event"
)

// TriggerKinds returns all supported auto-trigger kinds in canonical order.
func TriggerKinds() []TriggerKind {
	return []TriggerKind{TriggerCron, TriggerFileChange, TriggerGitEvent, TriggerPREvent}
}

// ValidTriggerKind reports whether k is a supported auto-trigger kind.
func ValidTriggerKind(k TriggerKind) bool {
	return slices.Contains(TriggerKinds(), k)
}

// MaxSlugBytes caps canonical bot, skill, and group identifiers.
const MaxSlugBytes = 64

// NormalizeSlug strips whitespace and an optional leading '@', lowercases ASCII
// letters, and validates that the identifier is a safe slug ([a-z0-9][a-z0-9_-]*).
// Rejects path separators, dots, and control characters so IDs are safe as
// single path segments.
func NormalizeSlug(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "@")
	s = strings.ToLower(s)
	if len(s) == 0 || len(s) > MaxSlugBytes {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLower && !isDigit {
				return "", false
			}
			continue
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return "", false
		}
	}
	return s, true
}

// NormalizeBotID normalizes and validates a bot identifier.
func NormalizeBotID(raw string) (BotID, bool) {
	slug, ok := NormalizeSlug(raw)
	return BotID(slug), ok
}

// NormalizeSkillID normalizes and validates a skill identifier.
func NormalizeSkillID(raw string) (SkillID, bool) {
	slug, ok := NormalizeSlug(raw)
	return SkillID(slug), ok
}

// NormalizeGroupID normalizes and validates a group identifier.
func NormalizeGroupID(raw string) (GroupID, bool) {
	slug, ok := NormalizeSlug(raw)
	return GroupID(slug), ok
}

// IsValidContentHash reports whether h has the canonical "sha256:<64 hex>" shape.
func IsValidContentHash(h string) bool {
	if len(h) != 71 || !strings.HasPrefix(h, "sha256:") {
		return false
	}
	for i := 7; i < len(h); i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// CapabilityClass groups MCP capabilities for .conduit/ repo trust gating.
type CapabilityClass string

const (
	CapClassReadOnly  CapabilityClass = "read_only"
	CapClassWrite     CapabilityClass = "write"
	CapClassShell     CapabilityClass = "shell"
	CapClassForbidden CapabilityClass = "forbidden"
)

// ClassifyCapability categorizes a capability for repo trust gating. Unknown
// capabilities default to CapClassWrite (fail-closed) so untrusted repos cannot
// smuggle unreviewed permissions.
func ClassifyCapability(c mcprules.Capability) CapabilityClass {
	switch c {
	case mcprules.CapPRMerge:
		return CapClassForbidden
	case mcprules.CapTerminalExec:
		return CapClassShell
	case mcprules.CapMemoryRead,
		mcprules.CapMemoryPropose,
		mcprules.CapBotMemoryRead,
		mcprules.CapNotesRead,
		mcprules.CapTodoRead,
		mcprules.CapCollabAskBot,
		mcprules.CapCollabPingBot,
		mcprules.CapThreadSummarize,
		mcprules.CapApprovalRequest:
		return CapClassReadOnly
	default:
		return CapClassWrite
	}
}

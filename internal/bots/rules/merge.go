package rules

import (
	"slices"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// ProfileLayerSummary captures the policy-relevant slice of one bot definition
// layer (builtin, user, or repo) for deterministic precedence resolution.
type ProfileLayerSummary struct {
	Present             bool
	Source              ProfileSource
	Role                mcprules.Role
	RecommendedTier     ModelTier
	ExtraCapabilities   []mcprules.Capability
	DeniedCapabilities  []mcprules.Capability
	WorkspaceWritable   *bool
	AutoTriggerCount    int
}

// ProfileMergeKind classifies the outcome of DecideProfileMerge.
type ProfileMergeKind string

const (
	ProfileMergeAllowed      ProfileMergeKind = "allowed"
	ProfileMergeInvalidFacts ProfileMergeKind = "invalid_facts"
)

// ProfileMergeFacts holds the ordered layers for one bot ID.
type ProfileMergeFacts struct {
	BotID   BotID
	Builtin ProfileLayerSummary
	User    ProfileLayerSummary
	Repo    ProfileLayerSummary
}

// ProfileMergeDecision reports the winning source, effective role, requested
// capabilities (before repo trust gating), and whether repo overrides apply.
type ProfileMergeDecision struct {
	Kind                  ProfileMergeKind
	Reason                string
	PrimarySource         ProfileSource
	DefinesRepoOverride   bool
	Role                  mcprules.Role
	RecommendedTier       ModelTier
	RequestedCapabilities []mcprules.Capability
	UserDenied            []mcprules.Capability
	RequestedWritable     bool
	RequestedAutoTriggers int
}

// DecideProfileMerge resolves bot configuration precedence:
// Builtin < User (~/.conduit) < Repo (<repo>/.conduit/).
//
// Invariants:
//   - At least one layer must be present and yield a valid mcprules.Role.
//   - Base capabilities come from mcprules.RolePolicy(role); layers may add
//     extra capabilities (never CapPRMerge) or explicitly deny capabilities.
//   - User-level DeniedCapabilities cannot be re-enabled by a Repo layer.
//   - WorkspaceWritable defaults to true only for roles that edit code/tests
//     (coder, tester) unless overridden by a higher layer.
func DecideProfileMerge(f ProfileMergeFacts) ProfileMergeDecision {
	if _, ok := NormalizeBotID(string(f.BotID)); !ok {
		return ProfileMergeDecision{Kind: ProfileMergeInvalidFacts, Reason: "bot_id is invalid"}
	}
	layers := []ProfileLayerSummary{f.Builtin, f.User, f.Repo}
	var primary ProfileSource
	var role mcprules.Role
	var tier ModelTier
	var writable *bool
	autoTriggers := 0

	for _, l := range layers {
		if !l.Present {
			continue
		}
		if l.AutoTriggerCount < 0 {
			return ProfileMergeDecision{Kind: ProfileMergeInvalidFacts, Reason: "auto_trigger count must not be negative"}
		}
		primary = l.Source
		if l.Role != "" {
			role = l.Role
		}
		if l.RecommendedTier != "" {
			tier = l.RecommendedTier
		}
		if l.WorkspaceWritable != nil {
			v := *l.WorkspaceWritable
			writable = &v
		}
		if l.AutoTriggerCount > 0 {
			autoTriggers += l.AutoTriggerCount
		}
	}

	if primary == "" {
		return ProfileMergeDecision{Kind: ProfileMergeInvalidFacts, Reason: "at least one profile layer must be present"}
	}
	roleSpec, ok := mcprules.RolePolicy(role)
	if !ok {
		return ProfileMergeDecision{Kind: ProfileMergeInvalidFacts, Reason: "merged bot profile has unknown or empty role"}
	}
	if tier != "" && !ValidModelTier(tier) {
		return ProfileMergeDecision{Kind: ProfileMergeInvalidFacts, Reason: "merged bot profile has invalid recommended_tier"}
	}

	// Collect denied capabilities; user denies cannot be undone by repo layer.
	// RoleAssistant is a personal orchestrator and must never gain terminal.exec.
	denied := []mcprules.Capability{mcprules.CapPRMerge}
	if role == mcprules.RoleAssistant {
		denied = append(denied, mcprules.CapTerminalExec)
	}
	for _, l := range layers {
		if !l.Present {
			continue
		}
		for _, c := range l.DeniedCapabilities {
			if c != "" && !slices.Contains(denied, c) {
				denied = append(denied, c)
			}
		}
	}

	// Build requested capabilities from role defaults + layer extras, minus denied.
	requested := make([]mcprules.Capability, 0, len(roleSpec.Allowed))
	addCap := func(c mcprules.Capability) {
		if c == "" || c == mcprules.CapPRMerge || slices.Contains(denied, c) || slices.Contains(requested, c) {
			return
		}
		requested = append(requested, c)
	}
	for _, c := range roleSpec.Allowed {
		addCap(c)
	}
	for _, l := range layers {
		if !l.Present {
			continue
		}
		for _, c := range l.ExtraCapabilities {
			addCap(c)
		}
	}

	reqWritable := role == mcprules.RoleCoder || role == mcprules.RoleTester
	if writable != nil {
		reqWritable = *writable
	}
	if role == mcprules.RoleAssistant {
		reqWritable = false
	}

	return ProfileMergeDecision{
		Kind:                  ProfileMergeAllowed,
		Reason:                "merged bot profile layers cleanly",
		PrimarySource:         primary,
		DefinesRepoOverride:   f.Repo.Present,
		Role:                  role,
		RecommendedTier:       tier,
		RequestedCapabilities: requested,
		UserDenied:            slices.Clone(f.User.DeniedCapabilities),
		RequestedWritable:     reqWritable,
		RequestedAutoTriggers: autoTriggers,
	}
}

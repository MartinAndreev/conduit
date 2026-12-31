package rules

import (
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/configuration"
)

// HarnessTarget identifies a concrete local harness and model selection.
type HarnessTarget struct {
	HarnessID           configuration.HarnessID
	ProviderID          string
	ModelID             string
	Variant             string
	SpeedMode           string
	ContextWindowTokens int64
}

// MappingSource reports which layer produced the resolved harness target.
type MappingSource string

const (
	MappingSourceNone            MappingSource = "none"
	MappingSourceProjectOverride MappingSource = "project_bot_override"
	MappingSourceGlobalOverride  MappingSource = "global_bot_override"
	MappingSourceTier            MappingSource = "tier_mapping"
)

// HarnessMappingKind classifies the outcome of DecideHarnessMapping.
type HarnessMappingKind string

const (
	MappingResolved     HarnessMappingKind = "resolved"
	MappingUnresolved   HarnessMappingKind = "unresolved"
	MappingInvalidEntry HarnessMappingKind = "invalid_entry"
	MappingInvalidFacts HarnessMappingKind = "invalid_facts"
)

// HarnessMappingFacts supplies all local mapping layers for one bot.
type HarnessMappingFacts struct {
	BotID              BotID
	RecommendedTier    ModelTier
	HasProjectOverride bool
	ProjectOverride    HarnessTarget
	HasGlobalOverride  bool
	GlobalOverride     HarnessTarget
	HasTierMapping     bool
	TierMapping        HarnessTarget
	SupportedHarnesses []configuration.HarnessID
}

// HarnessMappingDecision is the typed outcome of DecideHarnessMapping.
type HarnessMappingDecision struct {
	Kind   HarnessMappingKind
	Source MappingSource
	Target HarnessTarget
	Reason string
}

// DecideHarnessMapping resolves a bot's local harness/model without ever
// performing a silent paid fallback.
//
// Precedence:
//  1. Per-project bot override
//  2. Global bot override
//  3. Local tier mapping for RecommendedTier
//  4. Explicit MappingUnresolved
func DecideHarnessMapping(f HarnessMappingFacts) HarnessMappingDecision {
	if _, ok := NormalizeBotID(string(f.BotID)); !ok {
		return HarnessMappingDecision{Kind: MappingInvalidFacts, Source: MappingSourceNone, Reason: "bot_id is invalid"}
	}
	if len(f.SupportedHarnesses) == 0 {
		return HarnessMappingDecision{Kind: MappingInvalidFacts, Source: MappingSourceNone, Reason: "supported harnesses list is required"}
	}

	var chosen HarnessTarget
	var source MappingSource
	switch {
	case f.HasProjectOverride:
		chosen = f.ProjectOverride
		source = MappingSourceProjectOverride
	case f.HasGlobalOverride:
		chosen = f.GlobalOverride
		source = MappingSourceGlobalOverride
	case f.HasTierMapping:
		if f.RecommendedTier != "" && !ValidModelTier(f.RecommendedTier) {
			return HarnessMappingDecision{Kind: MappingInvalidFacts, Source: MappingSourceNone, Reason: "recommended_tier is invalid"}
		}
		chosen = f.TierMapping
		source = MappingSourceTier
	default:
		return HarnessMappingDecision{
			Kind:   MappingUnresolved,
			Source: MappingSourceNone,
			Reason: "no local harness/model mapping configured for this bot or recommended tier; configure ~/.conduit/bot-mappings.yaml explicitly",
		}
	}

	if errReason := validateHarnessTarget(chosen, f.SupportedHarnesses); errReason != "" {
		return HarnessMappingDecision{
			Kind:   MappingInvalidEntry,
			Source: source,
			Reason: errReason,
		}
	}
	providerID, modelID := configuration.CanonicalModel(chosen.HarnessID, chosen.ProviderID, chosen.ModelID)
	return HarnessMappingDecision{
		Kind:   MappingResolved,
		Source: source,
		Target: HarnessTarget{
			HarnessID:           chosen.HarnessID,
			ProviderID:          providerID,
			ModelID:             modelID,
			Variant:             strings.TrimSpace(chosen.Variant),
			SpeedMode:           strings.TrimSpace(chosen.SpeedMode),
			ContextWindowTokens: chosen.ContextWindowTokens,
		},
		Reason: "resolved local harness/model mapping from " + string(source),
	}
}

func validateHarnessTarget(t HarnessTarget, supported []configuration.HarnessID) string {
	if !slices.Contains(supported, t.HarnessID) {
		return "mapped harness_id is not a supported Conduit harness"
	}
	if strings.TrimSpace(t.ModelID) == "" {
		return "mapped model_id must not be empty"
	}
	if t.HarnessID == configuration.OpenCode && strings.TrimSpace(t.ProviderID) == "" {
		return "opencode harness mapping requires a non-empty provider_id"
	}
	return ""
}

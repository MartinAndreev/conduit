package rules

import (
	"slices"
	"strings"

	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// RepoTrustDecisionKind classifies the outcome of DecideRepoBotTrust.
type RepoTrustDecisionKind string

const (
	TrustNotRequired        RepoTrustDecisionKind = "not_required"
	TrustAllowed            RepoTrustDecisionKind = "trusted"
	TrustUntrustedBlocked   RepoTrustDecisionKind = "untrusted_blocked"
	TrustFingerprintChanged RepoTrustDecisionKind = "fingerprint_changed"
	TrustRevoked            RepoTrustDecisionKind = "revoked"
	TrustInvalidFacts       RepoTrustDecisionKind = "invalid_facts"
)

// RepoBotTrustFacts holds all explicit inputs needed to evaluate whether a
// repository's .conduit/ bot/skill/group definitions are trusted to execute
// write, shell, or auto-trigger operations.
type RepoBotTrustFacts struct {
	HasRepoManifest         bool
	ProjectID               string
	CurrentManifestHash     string
	StoredRecordFound       bool
	StoredStatus            TrustStatus
	StoredManifestHash      string
	StoredAllowWrite        bool
	StoredAllowShell        bool
	StoredAllowAutoTriggers bool
	RequestedCapabilities   []mcprules.Capability
	RequestedWritable       bool
	RequestedAutoTriggers   int
}

// RepoBotTrustDecision is the typed result of DecideRepoBotTrust.
type RepoBotTrustDecision struct {
	Kind                  RepoTrustDecisionKind
	Reason                string
	EffectiveCapabilities []mcprules.Capability
	DeniedCapabilities    []mcprules.Capability
	WorkspaceWritable     bool
	AutoTriggersAllowed   bool
	RequiresApproval      bool
}

// DecideRepoBotTrust deterministically evaluates whether a repository's
// .conduit/ definitions are trusted for the exact current manifest fingerprint.
//
// Invariants:
//   - CapPRMerge is unconditionally denied regardless of trust status.
//   - When HasRepoManifest is false, local/builtin bots apply without repo trust
//     gating (still excluding CapPRMerge).
//   - When a repo has a .conduit/ manifest and is untrusted, revoked, or its
//     manifest hash changed since approval, write capabilities, shell execution,
//     writable workspace access, and auto-triggers are all strictly blocked.
//   - Even when trusted for the exact manifest hash, granular consent flags
//     (StoredAllowWrite, StoredAllowShell, StoredAllowAutoTriggers) bound what
//     is granted.
func DecideRepoBotTrust(f RepoBotTrustFacts) RepoBotTrustDecision {
	if f.RequestedAutoTriggers < 0 {
		return RepoBotTrustDecision{
			Kind:   TrustInvalidFacts,
			Reason: "requested auto-trigger count must not be negative",
		}
	}
	if !f.HasRepoManifest {
		effective, denied := filterCapabilities(f.RequestedCapabilities, true, true)
		return RepoBotTrustDecision{
			Kind:                  TrustNotRequired,
			Reason:                "repository defines no .conduit/ bots, skills, or groups",
			EffectiveCapabilities: effective,
			DeniedCapabilities:    denied,
			WorkspaceWritable:     f.RequestedWritable,
			AutoTriggersAllowed:   true,
			RequiresApproval:      false,
		}
	}
	if strings.TrimSpace(f.ProjectID) == "" || !IsValidContentHash(f.CurrentManifestHash) {
		return RepoBotTrustDecision{
			Kind:   TrustInvalidFacts,
			Reason: "project_id and valid sha256 manifest_hash are required for repo trust evaluation",
		}
	}

	if !f.StoredRecordFound || f.StoredStatus == TrustStatusUntrusted {
		effective, denied := filterCapabilities(f.RequestedCapabilities, false, false)
		return RepoBotTrustDecision{
			Kind:                  TrustUntrustedBlocked,
			Reason:                "repository .conduit/ configuration has not been explicitly trusted; write, shell, and auto-triggers are blocked",
			EffectiveCapabilities: effective,
			DeniedCapabilities:    denied,
			WorkspaceWritable:     false,
			AutoTriggersAllowed:   false,
			RequiresApproval:      true,
		}
	}

	if f.StoredStatus == TrustStatusRevoked {
		effective, denied := filterCapabilities(f.RequestedCapabilities, false, false)
		return RepoBotTrustDecision{
			Kind:                  TrustRevoked,
			Reason:                "repository .conduit/ trust was revoked; write, shell, and auto-triggers are blocked",
			EffectiveCapabilities: effective,
			DeniedCapabilities:    denied,
			WorkspaceWritable:     false,
			AutoTriggersAllowed:   false,
			RequiresApproval:      true,
		}
	}

	if f.StoredStatus != TrustStatusTrusted {
		return RepoBotTrustDecision{
			Kind:   TrustInvalidFacts,
			Reason: "stored repo trust record has unknown status",
		}
	}

	if !IsValidContentHash(f.StoredManifestHash) || f.StoredManifestHash != f.CurrentManifestHash {
		effective, denied := filterCapabilities(f.RequestedCapabilities, false, false)
		return RepoBotTrustDecision{
			Kind:                  TrustFingerprintChanged,
			Reason:                "repository .conduit/ files changed since last approval; re-approval is required before write, shell, or auto-triggers can run",
			EffectiveCapabilities: effective,
			DeniedCapabilities:    denied,
			WorkspaceWritable:     false,
			AutoTriggersAllowed:   false,
			RequiresApproval:      true,
		}
	}

	effective, denied := filterCapabilities(f.RequestedCapabilities, f.StoredAllowWrite, f.StoredAllowShell)
	return RepoBotTrustDecision{
		Kind:                  TrustAllowed,
		Reason:                "repository .conduit/ manifest hash matches explicit human trust approval",
		EffectiveCapabilities: effective,
		DeniedCapabilities:    denied,
		WorkspaceWritable:     f.RequestedWritable && f.StoredAllowWrite,
		AutoTriggersAllowed:   f.StoredAllowAutoTriggers,
		RequiresApproval:      false,
	}
}

func filterCapabilities(requested []mcprules.Capability, allowWrite, allowShell bool) (effective, denied []mcprules.Capability) {
	seen := make(map[mcprules.Capability]bool, len(requested))
	for _, cap := range requested {
		if cap == "" || seen[cap] {
			continue
		}
		seen[cap] = true
		switch ClassifyCapability(cap) {
		case CapClassForbidden:
			denied = append(denied, cap)
		case CapClassReadOnly:
			effective = append(effective, cap)
		case CapClassShell:
			if allowShell {
				effective = append(effective, cap)
			} else {
				denied = append(denied, cap)
			}
		case CapClassWrite:
			if allowWrite {
				effective = append(effective, cap)
			} else {
				denied = append(denied, cap)
			}
		}
	}
	// Always ensure write/shell sentinels are explicitly listed in DeniedCapabilities
	// when blocked so MCP lease creation enforces them even against role defaults.
	if !allowWrite {
		for _, c := range writeGateCapabilities {
			if !slices.Contains(denied, c) {
				denied = append(denied, c)
			}
		}
	}
	if !allowShell {
		if !slices.Contains(denied, mcprules.CapTerminalExec) {
			denied = append(denied, mcprules.CapTerminalExec)
		}
	}
	if !slices.Contains(denied, mcprules.CapPRMerge) {
		denied = append(denied, mcprules.CapPRMerge)
	}
	return effective, denied
}

var writeGateCapabilities = []mcprules.Capability{
	mcprules.CapNotesWrite,
	mcprules.CapTodoWrite,
	mcprules.CapHandoverWrite,
	mcprules.CapVerificationRecord,
	mcprules.CapBotMemoryWrite,
	mcprules.CapBotUpdateSoul,
	mcprules.CapBotUpdateSkill,
	mcprules.CapThreadPause,
	mcprules.CapChatDeferTask,
	mcprules.CapPRComment,
	mcprules.CapPMWrite,
	mcprules.CapPluginWrite,
	mcprules.CapWorktreeDelete,
	mcprules.CapScheduleWrite,
}

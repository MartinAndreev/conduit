package rules

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/configuration"
	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

const (
	sampleHashA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sampleHashB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestNormalizeSlug(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"architect", "architect", true},
		{"@Architect", "architect", true},
		{"  @dev-squad_1 ", "dev-squad_1", true},
		{"", "", false},
		{"@", "", false},
		{"../etc", "", false},
		{"bot/name", "", false},
		{"-leading-dash", "", false},
		{"has space", "", false},
		{strings.Repeat("a", 65), "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeSlug(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeSlug(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDecideRepoBotTrust(t *testing.T) {
	coderCaps := []mcprules.Capability{
		mcprules.CapMemoryRead,
		mcprules.CapNotesWrite,
		mcprules.CapTodoWrite,
		mcprules.CapBotMemoryWrite,
		mcprules.CapTerminalExec,
		mcprules.CapPRMerge, // must always be stripped
	}

	cases := []struct {
		name               string
		facts              RepoBotTrustFacts
		wantKind           RepoTrustDecisionKind
		wantWritable       bool
		wantAutoTriggers   bool
		wantRequiresAppr   bool
		wantAllowed        []mcprules.Capability
		wantDeniedContains []mcprules.Capability
	}{
		{
			name: "no repo manifest allows local caps except pr.merge",
			facts: RepoBotTrustFacts{
				HasRepoManifest:       false,
				RequestedCapabilities: coderCaps,
				RequestedWritable:     true,
				RequestedAutoTriggers: 1,
			},
			wantKind:           TrustNotRequired,
			wantWritable:       true,
			wantAutoTriggers:   true,
			wantRequiresAppr:   false,
			wantAllowed:        []mcprules.Capability{mcprules.CapMemoryRead, mcprules.CapNotesWrite, mcprules.CapTodoWrite, mcprules.CapBotMemoryWrite, mcprules.CapTerminalExec},
			wantDeniedContains: []mcprules.Capability{mcprules.CapPRMerge},
		},
		{
			name: "invalid facts missing manifest hash",
			facts: RepoBotTrustFacts{
				HasRepoManifest:     true,
				ProjectID:           "proj-1",
				CurrentManifestHash: "not-a-hash",
			},
			wantKind: TrustInvalidFacts,
		},
		{
			name: "untrusted repo blocks write, shell, and auto-triggers",
			facts: RepoBotTrustFacts{
				HasRepoManifest:       true,
				ProjectID:             "proj-1",
				CurrentManifestHash:   sampleHashA,
				StoredRecordFound:     false,
				RequestedCapabilities: coderCaps,
				RequestedWritable:     true,
				RequestedAutoTriggers: 2,
			},
			wantKind:         TrustUntrustedBlocked,
			wantWritable:     false,
			wantAutoTriggers: false,
			wantRequiresAppr: true,
			wantAllowed:      []mcprules.Capability{mcprules.CapMemoryRead},
			wantDeniedContains: []mcprules.Capability{
				mcprules.CapNotesWrite,
				mcprules.CapTodoWrite,
				mcprules.CapBotMemoryWrite,
				mcprules.CapTerminalExec,
				mcprules.CapPRMerge,
			},
		},
		{
			name: "fingerprint changed after git pull revokes effective write/shell/auto-triggers",
			facts: RepoBotTrustFacts{
				HasRepoManifest:         true,
				ProjectID:               "proj-1",
				CurrentManifestHash:     sampleHashB,
				StoredRecordFound:       true,
				StoredStatus:            TrustStatusTrusted,
				StoredManifestHash:      sampleHashA,
				StoredAllowWrite:        true,
				StoredAllowShell:        true,
				StoredAllowAutoTriggers: true,
				RequestedCapabilities:   coderCaps,
				RequestedWritable:       true,
				RequestedAutoTriggers:   1,
			},
			wantKind:         TrustFingerprintChanged,
			wantWritable:     false,
			wantAutoTriggers: false,
			wantRequiresAppr: true,
			wantAllowed:      []mcprules.Capability{mcprules.CapMemoryRead},
			wantDeniedContains: []mcprules.Capability{
				mcprules.CapNotesWrite,
				mcprules.CapTerminalExec,
				mcprules.CapBotMemoryWrite,
			},
		},
		{
			name: "revoked trust blocks write/shell/auto-triggers",
			facts: RepoBotTrustFacts{
				HasRepoManifest:         true,
				ProjectID:               "proj-1",
				CurrentManifestHash:     sampleHashA,
				StoredRecordFound:       true,
				StoredStatus:            TrustStatusRevoked,
				StoredManifestHash:      sampleHashA,
				StoredAllowWrite:        true,
				StoredAllowShell:        true,
				StoredAllowAutoTriggers: true,
				RequestedCapabilities:   coderCaps,
				RequestedWritable:       true,
			},
			wantKind:           TrustRevoked,
			wantWritable:       false,
			wantAutoTriggers:   false,
			wantRequiresAppr:   true,
			wantAllowed:        []mcprules.Capability{mcprules.CapMemoryRead},
			wantDeniedContains: []mcprules.Capability{mcprules.CapTerminalExec, mcprules.CapNotesWrite},
		},
		{
			name: "trusted repo with write only keeps shell and auto-triggers blocked",
			facts: RepoBotTrustFacts{
				HasRepoManifest:         true,
				ProjectID:               "proj-1",
				CurrentManifestHash:     sampleHashA,
				StoredRecordFound:       true,
				StoredStatus:            TrustStatusTrusted,
				StoredManifestHash:      sampleHashA,
				StoredAllowWrite:        true,
				StoredAllowShell:        false,
				StoredAllowAutoTriggers: false,
				RequestedCapabilities:   coderCaps,
				RequestedWritable:       true,
				RequestedAutoTriggers:   1,
			},
			wantKind:           TrustAllowed,
			wantWritable:       true,
			wantAutoTriggers:   false,
			wantRequiresAppr:   false,
			wantAllowed:        []mcprules.Capability{mcprules.CapMemoryRead, mcprules.CapNotesWrite, mcprules.CapTodoWrite, mcprules.CapBotMemoryWrite},
			wantDeniedContains: []mcprules.Capability{mcprules.CapTerminalExec, mcprules.CapPRMerge},
		},
		{
			name: "trusted repo with full consent still forbids pr.merge",
			facts: RepoBotTrustFacts{
				HasRepoManifest:         true,
				ProjectID:               "proj-1",
				CurrentManifestHash:     sampleHashA,
				StoredRecordFound:       true,
				StoredStatus:            TrustStatusTrusted,
				StoredManifestHash:      sampleHashA,
				StoredAllowWrite:        true,
				StoredAllowShell:        true,
				StoredAllowAutoTriggers: true,
				RequestedCapabilities:   coderCaps,
				RequestedWritable:       true,
				RequestedAutoTriggers:   1,
			},
			wantKind:           TrustAllowed,
			wantWritable:       true,
			wantAutoTriggers:   true,
			wantRequiresAppr:   false,
			wantAllowed:        []mcprules.Capability{mcprules.CapMemoryRead, mcprules.CapNotesWrite, mcprules.CapTodoWrite, mcprules.CapBotMemoryWrite, mcprules.CapTerminalExec},
			wantDeniedContains: []mcprules.Capability{mcprules.CapPRMerge},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideRepoBotTrust(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (%s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.WorkspaceWritable != tc.wantWritable {
				t.Errorf("WorkspaceWritable = %v, want %v", got.WorkspaceWritable, tc.wantWritable)
			}
			if got.AutoTriggersAllowed != tc.wantAutoTriggers {
				t.Errorf("AutoTriggersAllowed = %v, want %v", got.AutoTriggersAllowed, tc.wantAutoTriggers)
			}
			if got.RequiresApproval != tc.wantRequiresAppr {
				t.Errorf("RequiresApproval = %v, want %v", got.RequiresApproval, tc.wantRequiresAppr)
			}
			for _, cap := range tc.wantAllowed {
				if !slices.Contains(got.EffectiveCapabilities, cap) {
					t.Errorf("EffectiveCapabilities %v missing %q", got.EffectiveCapabilities, cap)
				}
			}
			for _, cap := range tc.wantDeniedContains {
				if !slices.Contains(got.DeniedCapabilities, cap) {
					t.Errorf("DeniedCapabilities %v missing %q", got.DeniedCapabilities, cap)
				}
				if slices.Contains(got.EffectiveCapabilities, cap) {
					t.Errorf("EffectiveCapabilities illegally contains denied cap %q", cap)
				}
			}
		})
	}
}

func TestDecideBotMemoryUpdate(t *testing.T) {
	now := time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC)

	base := func() BotMemoryUpdateFacts {
		return BotMemoryUpdateFacts{
			Actor:                  MemoryActorBot,
			CallerBotID:            "coder",
			TargetBotID:            "coder",
			Scope:                  MemoryScopeProject,
			LeaseScopeKind:         mcprules.ScopeProjectThread,
			LeaseProjectID:         "proj-a",
			TargetProjectID:        "proj-a",
			ExistingFound:          true,
			ExistingVersion:        2,
			ExistingContentHash:    sampleHashA,
			RedactedContent:        "- Prefers table-driven Go tests",
			NewContentHash:         sampleHashB,
			RedactionPolicyVersion: "2",
			Now:                    now,
		}
	}

	cases := []struct {
		name        string
		edit        func() BotMemoryUpdateFacts
		wantKind    BotMemoryUpdateKind
		wantVersion int64
	}{
		{
			name:        "bot updates own project memory in bound project",
			edit:        base,
			wantKind:    MemoryUpdateAllowed,
			wantVersion: 3,
		},
		{
			name: "bot updates own global memory from project thread",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.Scope = MemoryScopeGlobal
				f.TargetProjectID = ""
				return f
			},
			wantKind:    MemoryUpdateAllowed,
			wantVersion: 3,
		},
		{
			name: "bot updates own global memory from global home",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.Scope = MemoryScopeGlobal
				f.LeaseScopeKind = mcprules.ScopeGlobalHome
				f.LeaseProjectID = ""
				f.TargetProjectID = ""
				f.ExistingFound = false
				f.ExistingVersion = 0
				f.ExistingContentHash = ""
				return f
			},
			wantKind:    MemoryUpdateAllowed,
			wantVersion: 1,
		},
		{
			name: "bot denied writing another project memory",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.TargetProjectID = "proj-b"
				return f
			},
			wantKind: MemoryUpdateCrossProjectDenied,
		},
		{
			name: "global home bot cannot write project memory",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.LeaseScopeKind = mcprules.ScopeGlobalHome
				f.LeaseProjectID = ""
				return f
			},
			wantKind: MemoryUpdateCrossProjectDenied,
		},
		{
			name: "bot denied writing another bot memory",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.TargetBotID = "reviewer"
				return f
			},
			wantKind: MemoryUpdateCrossBotDenied,
		},
		{
			name: "untrusted repo blocks bot memory writes",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.RepoUntrusted = true
				return f
			},
			wantKind: MemoryUpdateUntrustedRepoDenied,
		},
		{
			name: "human can edit project memory even when repo untrusted",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.Actor = MemoryActorHuman
				f.CallerBotID = ""
				f.RepoUntrusted = true
				return f
			},
			wantKind:    MemoryUpdateAllowed,
			wantVersion: 3,
		},
		{
			name: "project scope without project_id rejected",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.TargetProjectID = ""
				return f
			},
			wantKind: MemoryUpdateScopeInvalid,
		},
		{
			name: "global scope with project_id rejected",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.Scope = MemoryScopeGlobal
				f.TargetProjectID = "proj-a"
				return f
			},
			wantKind: MemoryUpdateScopeInvalid,
		},
		{
			name: "size limit enforced",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.MaxBytes = 10
				f.RedactedContent = "this exceeds ten bytes"
				return f
			},
			wantKind: MemoryUpdateSizeExceeded,
		},
		{
			name: "optimistic version conflict detected",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.HasExpectedVersion = true
				f.ExpectedVersion = 1
				return f
			},
			wantKind: MemoryUpdateConflict,
		},
		{
			name: "identical hash is no-op",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.NewContentHash = sampleHashA
				return f
			},
			wantKind:    MemoryUpdateNoOp,
			wantVersion: 2,
		},
		{
			name: "missing redaction policy version rejected",
			edit: func() BotMemoryUpdateFacts {
				f := base()
				f.RedactionPolicyVersion = ""
				return f
			},
			wantKind: MemoryUpdateInvalidFacts,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideBotMemoryUpdate(tc.edit())
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (%s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if tc.wantVersion != 0 && got.NextVersion != tc.wantVersion {
				t.Errorf("NextVersion = %d, want %d", got.NextVersion, tc.wantVersion)
			}
		})
	}
}

func TestDecideHarnessMapping(t *testing.T) {
	supported := configuration.Supported()
	claudeTarget := HarnessTarget{HarnessID: configuration.Claude, ModelID: "claude-sonnet-4-5"}
	codexTarget := HarnessTarget{HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"}
	ocBadTarget := HarnessTarget{HarnessID: configuration.OpenCode, ModelID: "gemini-2.5-pro"}

	cases := []struct {
		name       string
		facts      HarnessMappingFacts
		wantKind   HarnessMappingKind
		wantSource MappingSource
		wantModel  string
	}{
		{
			name: "project bot override beats global and tier",
			facts: HarnessMappingFacts{
				BotID:              "coder",
				RecommendedTier:    TierBalanced,
				HasProjectOverride: true,
				ProjectOverride:    codexTarget,
				HasGlobalOverride:  true,
				GlobalOverride:     claudeTarget,
				HasTierMapping:     true,
				TierMapping:        claudeTarget,
				SupportedHarnesses: supported,
			},
			wantKind:   MappingResolved,
			wantSource: MappingSourceProjectOverride,
			wantModel:  "gpt-5.3-codex",
		},
		{
			name: "tier mapping used when no bot override",
			facts: HarnessMappingFacts{
				BotID:              "architect",
				RecommendedTier:    TierReasoning,
				HasTierMapping:     true,
				TierMapping:        claudeTarget,
				SupportedHarnesses: supported,
			},
			wantKind:   MappingResolved,
			wantSource: MappingSourceTier,
			wantModel:  "claude-sonnet-4-5",
		},
		{
			name: "unresolved when no mapping configured (no silent fallback)",
			facts: HarnessMappingFacts{
				BotID:              "architect",
				RecommendedTier:    TierReasoning,
				SupportedHarnesses: supported,
			},
			wantKind:   MappingUnresolved,
			wantSource: MappingSourceNone,
		},
		{
			name: "opencode without provider_id rejected",
			facts: HarnessMappingFacts{
				BotID:              "coder",
				RecommendedTier:    TierFast,
				HasTierMapping:     true,
				TierMapping:        ocBadTarget,
				SupportedHarnesses: supported,
			},
			wantKind:   MappingInvalidEntry,
			wantSource: MappingSourceTier,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideHarnessMapping(tc.facts)
			if got.Kind != tc.wantKind {
				t.Fatalf("Kind = %q (%s), want %q", got.Kind, got.Reason, tc.wantKind)
			}
			if got.Source != tc.wantSource {
				t.Errorf("Source = %q, want %q", got.Source, tc.wantSource)
			}
			if tc.wantModel != "" && got.Target.ModelID != tc.wantModel {
				t.Errorf("ModelID = %q, want %q", got.Target.ModelID, tc.wantModel)
			}
		})
	}
}

func TestDecideProfileMerge(t *testing.T) {
	trueVal := true
	dec := DecideProfileMerge(ProfileMergeFacts{
		BotID: "coder",
		Builtin: ProfileLayerSummary{
			Present:         true,
			Source:          SourceBuiltin,
			Role:            mcprules.RoleCoder,
			RecommendedTier: TierBalanced,
		},
		User: ProfileLayerSummary{
			Present:            true,
			Source:             SourceUser,
			DeniedCapabilities: []mcprules.Capability{mcprules.CapTerminalExec},
		},
		Repo: ProfileLayerSummary{
			Present:           true,
			Source:            SourceRepo,
			RecommendedTier:   TierReasoning,
			ExtraCapabilities: []mcprules.Capability{mcprules.CapTerminalExec, mcprules.CapPRMerge},
			WorkspaceWritable: &trueVal,
			AutoTriggerCount:  1,
		},
	})
	if dec.Kind != ProfileMergeAllowed {
		t.Fatalf("unexpected kind %q: %s", dec.Kind, dec.Reason)
	}
	if dec.PrimarySource != SourceRepo || !dec.DefinesRepoOverride {
		t.Fatalf("expected repo primary source, got %q (definesRepo=%v)", dec.PrimarySource, dec.DefinesRepoOverride)
	}
	if dec.RecommendedTier != TierReasoning {
		t.Errorf("RecommendedTier = %q, want reasoning", dec.RecommendedTier)
	}
	if slices.Contains(dec.RequestedCapabilities, mcprules.CapTerminalExec) {
		t.Error("repo layer must not re-enable user-denied terminal.exec")
	}
	if slices.Contains(dec.RequestedCapabilities, mcprules.CapPRMerge) {
		t.Error("pr.merge must never be included")
	}
	if dec.RequestedAutoTriggers != 1 {
		t.Errorf("RequestedAutoTriggers = %d, want 1", dec.RequestedAutoTriggers)
	}
}

func TestDecideHarnessMappingRepairsSavedAntigravityModel(t *testing.T) {
	got := DecideHarnessMapping(HarnessMappingFacts{
		BotID:              "butters",
		SupportedHarnesses: configuration.Supported(),
		HasGlobalOverride:  true,
		GlobalOverride:     HarnessTarget{HarnessID: configuration.Antigravity, ProviderID: "google", ModelID: "gemini-neon", Variant: "xhigh"},
	})
	want := HarnessTarget{HarnessID: configuration.Antigravity, ModelID: "gemini-4-neon", Variant: "xhigh"}
	if got.Kind != MappingResolved || got.Target != want {
		t.Fatalf("decision = %+v, want target %+v", got, want)
	}
}

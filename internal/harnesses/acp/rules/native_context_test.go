package rules

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestDecideNativeContextPolicy(t *testing.T) {
	evidence := []provider.NativeContextEvidence{{
		Source: provider.NativeContextMCP, State: provider.NativeContextBlockedVerified,
		Proof: provider.NativeContextProofSideEffect, HarnessVersion: "1.0.0", LaunchConfigHash: "hash",
	}}
	tests := []struct {
		name     string
		version  string
		hash     string
		evidence []provider.NativeContextEvidence
		want     provider.NativeContextState
	}{
		{"matching evidence", "1.0.0", "hash", evidence, provider.NativeContextBlockedVerified},
		{"different version", "1.0.1", "hash", evidence, provider.NativeContextPossible},
		{"different config hash", "1.0.0", "other", evidence, provider.NativeContextPossible},
		{"no evidence", "1.0.0", "hash", nil, provider.NativeContextPossible},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecideNativeContextPolicy(provider.NativeContextFacts{
				Source: provider.NativeContextMCP, HarnessVersion: tt.version, LaunchConfigHash: tt.hash, Evidence: tt.evidence,
			})
			if got.Kind != tt.want || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s", got, tt.want)
			}
		})
	}
}

func TestDecideProtectedPathsPolicy(t *testing.T) {
	evidence := []provider.ProtectedPathsEvidence{{ReadDenied: true, WriteDenied: true, HarnessVersion: "1.0.0", LaunchConfigHash: "hash", Platform: "darwin"}}
	tests := []struct {
		name     string
		version  string
		hash     string
		evidence []provider.ProtectedPathsEvidence
		want     provider.ProtectedPathsState
	}{
		{"matching evidence", "1.0.0", "hash", evidence, provider.ProtectedPathsEnforced},
		{"different version", "1.0.1", "hash", evidence, provider.ProtectedPathsUnknown},
		{"different config hash", "1.0.0", "other", evidence, provider.ProtectedPathsUnknown},
		{"no evidence", "1.0.0", "hash", nil, provider.ProtectedPathsUnknown},
	}
	// Every case runs on the recorded platform; another platform is covered by
	// provider.DecideProtectedPaths.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecideProtectedPathsPolicy(provider.ProtectedPathsFacts{HarnessVersion: tt.version, LaunchConfigHash: tt.hash, Platform: "darwin", Evidence: tt.evidence})
			if got.Kind != tt.want || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s", got, tt.want)
			}
		})
	}
}

func TestDecideLaunchProtectedPaths(t *testing.T) {
	evidence := []provider.ProtectedPathsEvidence{{ReadDenied: true, WriteDenied: true, HarnessVersion: "1.5.13", LaunchConfigHash: "hash", Platform: "darwin"}}
	facts := provider.ProtectedPathsFacts{HarnessVersion: "1.5.13", LaunchConfigHash: "hash", Platform: "darwin", Evidence: evidence}
	tests := []struct {
		name           string
		sandboxPlanned bool
		sandboxApplied bool
		refusal        string
		facts          provider.ProtectedPathsFacts
		want           provider.ProtectedPathsState
		wantReason     string
	}{
		{"sandbox applied with matching evidence", true, true, "", facts, provider.ProtectedPathsEnforced, ""},
		{"sandbox refused overrides matching evidence", true, false, "no OS sandbox on this platform", facts, provider.ProtectedPathsUnknown, "no OS sandbox on this platform"},
		{"sandbox refused without explicit reason", true, false, "", facts, provider.ProtectedPathsUnknown, "ACP agent launched without an OS sandbox"},
		{"no launch planner delegates to policy", false, false, "", provider.ProtectedPathsFacts{HarnessVersion: "1.5.13", LaunchConfigHash: "", Platform: "darwin", Evidence: evidence}, provider.ProtectedPathsUnknown, ""},
		{"sandbox applied with mismatched platform", true, true, "", provider.ProtectedPathsFacts{HarnessVersion: "1.5.13", LaunchConfigHash: "hash", Platform: "linux", Evidence: evidence}, provider.ProtectedPathsUnknown, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecideLaunchProtectedPaths(tt.sandboxPlanned, tt.sandboxApplied, tt.refusal, tt.facts)
			if got.Kind != tt.want || got.Reason == "" {
				t.Fatalf("decision = %+v, want %s", got, tt.want)
			}
			if tt.wantReason != "" && got.Reason != tt.wantReason {
				t.Fatalf("reason = %q, want %q", got.Reason, tt.wantReason)
			}
		})
	}
}

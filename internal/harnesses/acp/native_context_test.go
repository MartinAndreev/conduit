package acp

import (
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestSnapshotReportsNativeContextDefaults(t *testing.T) {
	// An observed session/new with mcpServers:[] must not change the state.
	adapter := New(testDescriptor(), Config{})
	report := adapter.capabilities(provider.ModelSelection{}, AgentFacts{Observed: true, AgentVersion: "1.0.0"}, LaunchPlan{}, time.Now()).NativeContext
	for _, source := range provider.NativeContextSources() {
		if got := report.SourceState(source); got != provider.NativeContextPossible {
			t.Fatalf("%s = %s, want possible", source, got)
		}
	}
	if len(report.Sources) != len(provider.NativeContextSources()) {
		t.Fatalf("sources = %+v", report.Sources)
	}
	if report.ProtectedPaths != provider.ProtectedPathsUnknown {
		t.Fatalf("protected paths = %s, want unknown", report.ProtectedPaths)
	}
}

func TestSnapshotUsesLaunchPlanForProtectedPaths(t *testing.T) {
	desc := testDescriptor()
	desc.NativeContextEvidence = provider.NativeContextEvidenceSet{
		ProtectedPaths: []provider.ProtectedPathsEvidence{{
			ReadDenied: true, WriteDenied: true,
			HarnessVersion: "1.0.0", LaunchConfigHash: "recorded-hash", Platform: "darwin",
		}},
	}
	desc.PlanLaunch = func(executable, workspaceDir string) LaunchPlan {
		return LaunchPlan{ConfigHash: "recorded-hash", Platform: "darwin", SandboxApplied: true}
	}
	adapter := New(desc, Config{})

	// Matching sandboxed launch reports enforced.
	enforced := adapter.capabilities(provider.ModelSelection{}, AgentFacts{Observed: true, AgentVersion: "1.0.0"}, LaunchPlan{ConfigHash: "recorded-hash", Platform: "darwin", SandboxApplied: true}, time.Now()).NativeContext
	if enforced.ProtectedPaths != provider.ProtectedPathsEnforced {
		t.Fatalf("matching launch protected_paths = %s, want enforced", enforced.ProtectedPaths)
	}

	// Refused sandbox keeps protected_paths unknown with the refusal reason even if hash/version match.
	unsandboxed := adapter.capabilities(provider.ModelSelection{}, AgentFacts{Observed: true, AgentVersion: "1.0.0"}, LaunchPlan{ConfigHash: "recorded-hash", Platform: "darwin", SandboxApplied: false, SandboxRefusal: "sandbox-exec missing"}, time.Now()).NativeContext
	if unsandboxed.ProtectedPaths != provider.ProtectedPathsUnknown || unsandboxed.ProtectedPathsReason != "sandbox-exec missing" {
		t.Fatalf("unsandboxed launch = %+v, want unknown with refusal reason", unsandboxed)
	}

	// Inspect (zero LaunchPlan) stays unknown.
	inspected := adapter.capabilities(provider.ModelSelection{}, AgentFacts{}, LaunchPlan{}, time.Now()).NativeContext
	if inspected.ProtectedPaths != provider.ProtectedPathsUnknown {
		t.Fatalf("inspect protected_paths = %s, want unknown", inspected.ProtectedPaths)
	}
}

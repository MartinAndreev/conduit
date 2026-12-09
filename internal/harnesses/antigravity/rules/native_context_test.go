package rules

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestNativeContextEvidenceNeverClaimsNativeSourcesWithoutProof(t *testing.T) {
	evidence := NativeContextEvidence()
	if len(evidence.Sources) != 0 {
		t.Fatalf("unexpected native source evidence without admissible proof: %+v", evidence.Sources)
	}
	for _, source := range provider.NativeContextSources() {
		decision := provider.DecideNativeContext(provider.NativeContextFacts{
			Source: source, HarnessVersion: "1.5.13", LaunchConfigHash: RecordedLaunchConfigHash, Evidence: evidence.Sources,
		})
		if decision.Kind != provider.NativeContextPossible {
			t.Fatalf("%s = %s, want possible", source, decision.Kind)
		}
	}
}

func TestProtectedPathsEvidenceMatchesOnlyRecordedTuple(t *testing.T) {
	evidence := NativeContextEvidence().ProtectedPaths
	cases := []struct {
		name     string
		version  string
		hash     string
		platform string
		want     provider.ProtectedPathsState
	}{
		{"recorded macOS 1.5.13", "1.5.13", RecordedLaunchConfigHash, "darwin", provider.ProtectedPathsEnforced},
		{"different version", "1.5.14", RecordedLaunchConfigHash, "darwin", provider.ProtectedPathsUnknown},
		{"empty version", "", RecordedLaunchConfigHash, "darwin", provider.ProtectedPathsUnknown},
		{"different launch hash", "1.5.13", "other-hash", "darwin", provider.ProtectedPathsUnknown},
		{"empty launch hash", "1.5.13", "", "darwin", provider.ProtectedPathsUnknown},
		{"linux", "1.5.13", RecordedLaunchConfigHash, "linux", provider.ProtectedPathsUnknown},
		{"windows", "1.5.13", RecordedLaunchConfigHash, "windows", provider.ProtectedPathsUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := provider.DecideProtectedPaths(provider.ProtectedPathsFacts{
				HarnessVersion: tc.version, LaunchConfigHash: tc.hash, Platform: tc.platform, Evidence: evidence,
			})
			if got.Kind != tc.want || got.Reason == "" {
				t.Fatalf("DecideProtectedPaths = %+v, want %s", got, tc.want)
			}
		})
	}
}

package rules

import "github.com/MartinAndreev/conduit/internal/sessions/provider"

// RecordedLaunchConfigHash is the launch hash of this adapter's Antigravity
// ACP launch: "<antigravity>" acp --sandbox --include-default-customizations=false.
// It is a literal on purpose: computing it from the current launch would match
// any launch. A test in the parent package compares it with launchConfigHash(),
// so a launch change needs a new live recording. It binds the live recordings
// of 2026-11-23 in specs/012-project-memory/evidence.md.
const RecordedLaunchConfigHash = "e693d5858f8cc4e8832685b8476ee6122b94a2562b3f7649b396fcab17c726ef"

// NativeContextEvidence is the Antigravity evidence table, transcribed from
// specs/012-project-memory/evidence.md. Entries must never be added without a
// live recording through the adapter's launch. Native sources have no
// admissible proof there, so they have no entries and stay possible.
func NativeContextEvidence() provider.NativeContextEvidenceSet {
	return provider.NativeContextEvidenceSet{
		ProtectedPaths: []provider.ProtectedPathsEvidence{{
			ReadDenied: true, WriteDenied: true,
			HarnessVersion: "1.5.13", LaunchConfigHash: RecordedLaunchConfigHash, Platform: "darwin",
		}},
	}
}

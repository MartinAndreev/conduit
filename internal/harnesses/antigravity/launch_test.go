package antigravity

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/harnesses/acp"
	"github.com/MartinAndreev/conduit/internal/harnesses/antigravity/rules"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestPlanLaunchUsesBuiltInSandboxAndDisablesDefaultCustomizations(t *testing.T) {
	plan := planLaunch("agy", "/workspace", "darwin")
	wantArgs := []string{"acp", "--sandbox", "--include-default-customizations=false"}
	if plan.Spec.Path != "agy" || !slices.Equal(plan.Spec.Args, wantArgs) || plan.Spec.Dir != "/workspace" || len(plan.Spec.Env) != 0 {
		t.Fatalf("spec = %+v, want agy %q in /workspace with nil env", plan.Spec, wantArgs)
	}
	if !plan.SandboxApplied || plan.SandboxRefusal != "" || plan.Platform != "darwin" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.ConfigHash != launchConfigHash() || len(plan.ConfigHash) != 64 {
		t.Fatalf("ConfigHash = %q, want 64-hex %q", plan.ConfigHash, launchConfigHash())
	}
	// Hash must not depend on executable path or workspace directory.
	other := planLaunch("/opt/bin/agy", "/other-ws", "linux")
	if other.ConfigHash != plan.ConfigHash {
		t.Fatalf("ConfigHash depended on host paths: %s != %s", other.ConfigHash, plan.ConfigHash)
	}
}

// RecordedLaunchConfigHash is a literal bound to the live recordings of
// 2026-11-23. Any launch argument change breaks this test until a new live
// recording updates the hash.
func TestRecordedLaunchConfigHashMatchesCurrentLaunch(t *testing.T) {
	if got := launchConfigHash(); got != rules.RecordedLaunchConfigHash {
		t.Fatalf("launchConfigHash() = %s, want recorded %s", got, rules.RecordedLaunchConfigHash)
	}
}

func TestOpenSessionProtectedPathsBoundToPlatformVersionAndHash(t *testing.T) {
	cases := []struct {
		name     string
		platform string
		version  string
		want     provider.ProtectedPathsState
	}{
		{"recorded darwin 1.5.13", "darwin", "1.5.13", provider.ProtectedPathsEnforced},
		{"other version on darwin", "darwin", "1.5.14", provider.ProtectedPathsUnknown},
		{"unknown version on darwin", "darwin", "dev-build", provider.ProtectedPathsUnknown},
		{"linux 1.5.13", "linux", "1.5.13", provider.ProtectedPathsUnknown},
		{"windows 1.5.13", "windows", "1.5.13", provider.ProtectedPathsUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			responses := loadResponses(t)
			responses["initialize"] = json.RawMessage(strings.Replace(string(responses["initialize"]), `"1.5.13"`, `"`+tc.version+`"`, 1))
			launcher := &fakeLauncher{t: t, responses: responses}
			desc := Descriptor()
			desc.PlanLaunch = func(execPath, workspaceDir string) acp.LaunchPlan {
				return planLaunch(execPath, workspaceDir, tc.platform)
			}
			adapter := acp.New(desc, acp.Config{Launcher: launcher, StopGrace: 200 * time.Millisecond})
			workspace := t.TempDir()
			opened, err := adapter.OpenSession(context.Background(), provider.OpenSessionRequest{
				RequestID:      "open",
				Assignment:     provider.AssignmentRef{AssignmentID: "a-1", Revision: 1},
				Workspace:      provider.WorkspaceBinding{Path: workspace, Writable: true},
				Model:          provider.ModelSelection{ModelID: "gemini-3.8-flash", Variant: "low"},
				ResultContract: provider.ResultContractRef{Requested: provider.SchemaNone},
				PermissionMode: provider.PermissionDeny,
			})
			if err != nil {
				t.Fatalf("OpenSession: %v", err)
			}
			defer opened.Session.Close(context.Background(), provider.CloseSessionRequest{Session: opened.Session.Ref(), Policy: provider.CloseInterruptThenClose})

			reported, ok := opened.Session.(interface{ LaunchConfigHash() string })
			if !ok || reported.LaunchConfigHash() != rules.RecordedLaunchConfigHash {
				t.Fatalf("LaunchConfigHash() = %q (ok=%t), want %q", reported.LaunchConfigHash(), ok, rules.RecordedLaunchConfigHash)
			}
			report := opened.Session.Capabilities().NativeContext
			if report.ProtectedPaths != tc.want {
				t.Fatalf("ProtectedPaths = %s (reason=%q), want %s", report.ProtectedPaths, report.ProtectedPathsReason, tc.want)
			}
			for _, source := range provider.NativeContextSources() {
				if got := report.SourceState(source); got != provider.NativeContextPossible {
					t.Fatalf("native source %s = %s, want possible", source, got)
				}
			}
		})
	}
}

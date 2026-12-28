package rules

import "testing"

func TestDecideToolPermission(t *testing.T) {
	want := map[string]ToolPermissionKind{
		"Bash":                 ToolPermissionAskHuman,
		"SandboxNetworkAccess": ToolPermissionAskHuman,
		"mcp__other__deploy":   ToolPermissionAskHuman,
		"AskUserQuestion":      ToolPermissionRefuse,
		"ExitPlanMode":         ToolPermissionRefuse,
		"":                     ToolPermissionRefuse,
	}
	for tool, kind := range want {
		if got := DecideToolPermission(ToolPermissionFacts{ToolName: tool}); got.Kind != kind || got.Reason == "" {
			t.Errorf("DecideToolPermission(%q) = %+v, want %s with a reason", tool, got, kind)
		}
	}
}

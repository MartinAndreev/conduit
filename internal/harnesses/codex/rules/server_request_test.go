package rules

import "testing"

func TestDecideServerRequest(t *testing.T) {
	tests := []struct {
		facts ServerRequestFacts
		want  ServerRequestKind
	}{
		{ServerRequestFacts{Method: MethodCommandApproval, AsksPermission: true}, ServerRequestAskHuman},
		{ServerRequestFacts{Method: MethodFileChangeApproval, AsksPermission: true}, ServerRequestAskHuman},
		{ServerRequestFacts{Method: MethodPermissionsApproval, AsksPermission: true}, ServerRequestAskHuman},
		{ServerRequestFacts{Method: MethodElicitation, AsksPermission: true, ToolApproval: true}, ServerRequestAskHuman},
		{ServerRequestFacts{Method: MethodElicitation, AsksPermission: true}, ServerRequestDecline},
		{ServerRequestFacts{Method: "item/tool/requestUserInput", AsksPermission: true}, ServerRequestUnsupported},
		{ServerRequestFacts{Method: MethodElicitation, AsksPermission: true, ToolApproval: true, ReadOnly: true}, ServerRequestAskHuman},
		{ServerRequestFacts{Method: MethodCommandApproval, AsksPermission: true, ReadOnly: true}, ServerRequestUnsupported},
		{ServerRequestFacts{Method: MethodCommandApproval}, ServerRequestUnsupported},
	}
	for _, tc := range tests {
		if got := DecideServerRequest(tc.facts); got.Kind != tc.want || got.Reason == "" {
			t.Errorf("DecideServerRequest(%+v) = %+v, want %s with a reason", tc.facts, got, tc.want)
		}
	}
}

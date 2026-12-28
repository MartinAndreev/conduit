package rules

import "slices"

type ToolPermissionKind string

const (
	ToolPermissionAskHuman ToolPermissionKind = "ask_human"
	// ToolPermissionRefuse answers with a denial without asking anybody.
	ToolPermissionRefuse ToolPermissionKind = "refuse"
)

// InteractionTools need an answer that a yes/no approval card cannot carry: a
// choice, or a plan to discuss.
var InteractionTools = []string{"AskUserQuestion", "EnterPlanMode", "ExitPlanMode"}

type ToolPermissionFacts struct{ ToolName string }

// ToolPermissionDecision carries a Reason that claude and the user both see.
type ToolPermissionDecision struct {
	Kind   ToolPermissionKind
	Reason string
}

// DecideToolPermission says who answers a can_use_tool request.
func DecideToolPermission(f ToolPermissionFacts) ToolPermissionDecision {
	switch {
	case f.ToolName == "":
		return ToolPermissionDecision{Kind: ToolPermissionRefuse, Reason: "the request names no tool"}
	case slices.Contains(InteractionTools, f.ToolName):
		return ToolPermissionDecision{Kind: ToolPermissionRefuse, Reason: "Conduit has no dialog for this tool; ask in a normal chat message"}
	default:
		return ToolPermissionDecision{Kind: ToolPermissionAskHuman, Reason: "a human answers with an approval card"}
	}
}

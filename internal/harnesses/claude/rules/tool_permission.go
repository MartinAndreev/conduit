package rules

import (
	"slices"
	"strings"
)

type ToolPermissionKind string

const (
	ToolPermissionAskHuman ToolPermissionKind = "ask_human"
	// ToolPermissionRefuse answers with a denial without asking anybody.
	ToolPermissionRefuse ToolPermissionKind = "refuse"
	// ToolPermissionAllow runs the tool without asking anybody.
	ToolPermissionAllow ToolPermissionKind = "allow"
)

// InteractionTools need an answer that a yes/no approval card cannot carry: a
// choice, or a plan to discuss.
var InteractionTools = []string{"AskUserQuestion", "EnterPlanMode", "ExitPlanMode"}

type ToolPermissionFacts struct {
	ToolName string
	// ReadOnlySession is true when the session may not change the workspace.
	ReadOnlySession bool
	// ReadOnlyTool is true when the MCP server of the tool declares that the
	// tool only reads.
	ReadOnlyTool bool
}

// IsMCPTool reports whether claude calls an MCP server with this tool.
func IsMCPTool(name string) bool { return strings.HasPrefix(name, "mcp__") }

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
	case IsMCPTool(f.ToolName) && f.ReadOnlyTool:
		return ToolPermissionDecision{Kind: ToolPermissionAllow, Reason: "the MCP server declares that the tool only reads"}
	case f.ReadOnlySession && !IsMCPTool(f.ToolName):
		return ToolPermissionDecision{Kind: ToolPermissionRefuse, Reason: "the bot is read-only here"}
	default:
		return ToolPermissionDecision{Kind: ToolPermissionAskHuman, Reason: "a human answers with an approval card"}
	}
}

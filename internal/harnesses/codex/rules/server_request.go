package rules

type ServerRequestKind string

const (
	ServerRequestAskHuman ServerRequestKind = "ask_human"
	// ServerRequestDecline answers the request with a refusal that Codex
	// understands; ServerRequestUnsupported answers with a protocol error.
	ServerRequestDecline     ServerRequestKind = "decline"
	ServerRequestUnsupported ServerRequestKind = "unsupported"
)

// Native requests that a yes or no can answer.
const (
	MethodCommandApproval     = "item/commandExecution/requestApproval"
	MethodFileChangeApproval  = "item/fileChange/requestApproval"
	MethodPermissionsApproval = "item/permissions/requestApproval"
	// MethodElicitation carries both approvals of MCP tool calls and forms that
	// an MCP server wants filled in.
	MethodElicitation = "mcpServer/elicitation/request"
)

type ServerRequestFacts struct {
	Method string
	// AsksPermission is true when the session was opened in ask mode.
	AsksPermission bool
	// ReadOnly is true when the session may not change the workspace. Then only
	// the tools of the user's own MCP servers are left to ask about.
	ReadOnly bool
	// ToolApproval is true for an elicitation in which Codex itself asks
	// whether an MCP tool may run.
	ToolApproval bool
}

type ServerRequestDecision struct {
	Kind   ServerRequestKind
	Reason string
}

// DecideServerRequest says how a request sent by the App Server is answered.
func DecideServerRequest(f ServerRequestFacts) ServerRequestDecision {
	if !f.AsksPermission {
		return ServerRequestDecision{Kind: ServerRequestUnsupported, Reason: "the session was opened without permission requests"}
	}
	if f.ReadOnly && f.Method != MethodElicitation {
		return ServerRequestDecision{Kind: ServerRequestUnsupported, Reason: "the session is read-only"}
	}
	switch f.Method {
	case MethodCommandApproval, MethodFileChangeApproval, MethodPermissionsApproval:
		return ServerRequestDecision{Kind: ServerRequestAskHuman, Reason: "a human answers with an approval card"}
	case MethodElicitation:
		if f.ToolApproval {
			return ServerRequestDecision{Kind: ServerRequestAskHuman, Reason: "a human answers with an approval card"}
		}
		return ServerRequestDecision{Kind: ServerRequestDecline, Reason: "Conduit has no form for questions from an MCP server"}
	default:
		return ServerRequestDecision{Kind: ServerRequestUnsupported, Reason: "Conduit does not support this request"}
	}
}

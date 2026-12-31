package rules

import (
	"slices"
	"strings"
)

// AgentRequestKind is the automatic answer policy for an agent→client request.
type AgentRequestKind string

const (
	AgentRequestAnswerPermission   AgentRequestKind = "answer_permission"
	AgentRequestDeclineElicitation AgentRequestKind = "decline_elicitation"
	AgentRequestReject             AgentRequestKind = "reject"
)

type AgentRequestFacts struct {
	Method string
}

type AgentRequestDecision struct {
	Kind   AgentRequestKind
	Reason string
}

// DecideAgentRequest classifies every agent request. Only permission requests can
// reach a human, and only when the session was opened in ask mode.
// fs/* and terminal/* are rejected because the client advertises neither
// capability; unknown methods are rejected as well.
func DecideAgentRequest(f AgentRequestFacts) AgentRequestDecision {
	switch f.Method {
	case "session/request_permission":
		return AgentRequestDecision{
			Kind:   AgentRequestAnswerPermission,
			Reason: "permission requests are answered under the session's permission mode",
		}
	case "elicitation/create":
		return AgentRequestDecision{
			Kind:   AgentRequestDeclineElicitation,
			Reason: "questions are declined; question round-trip is unsupported",
		}
	default:
		return AgentRequestDecision{
			Kind:   AgentRequestReject,
			Reason: "agent request is not supported by this client",
		}
	}
}

// PermissionOption is one native option offered by session/request_permission.
type PermissionOption struct {
	OptionID string
	Kind     string
}

type PermissionAnswerKind string

const (
	PermissionAnswerAllowOnce  PermissionAnswerKind = "allow_once"
	PermissionAnswerRejectOnce PermissionAnswerKind = "reject_once"
	PermissionAnswerCancelled  PermissionAnswerKind = "cancelled"
)

type PermissionAnswerFacts struct {
	Options []PermissionOption
	// ToolKind is the structured ACP toolCall.kind (e.g. "execute", "edit", "other").
	// Privileged built-in kinds are NEVER auto-approved even if metadata claims an MCP server.
	ToolKind string
	// StructuredMCPServer is the structured MCP server identity from protocol
	// metadata (toolCall._meta.mcpServer / serverName), NEVER free-text display Title.
	StructuredMCPServer string
	// DispatchedMCPServer is the server a call goes to through the agent's own
	// MCP tool (Descriptor.MCPCallOf). The agent runs exactly that call, so
	// ToolKind says nothing more about it.
	DispatchedMCPServer string
	// AllowedMCPServers lists Conduit-managed MCP server names (e.g. "conduit")
	// eligible for pre-approval.
	AllowedMCPServers []string
}

// PermissionAnswerDecision carries the option to select when Kind is
// PermissionAnswerAllowOnce or PermissionAnswerRejectOnce.
type PermissionAnswerDecision struct {
	Kind     PermissionAnswerKind
	OptionID string
	Reason   string
}

// DecidePermissionAnswer allows a permission request ONLY when its structured
// MCP server identity exactly matches one of AllowedMCPServers and its tool
// kind is not a privileged built-in harness tool (execute/edit/write/delete/move/fetch/read).
// Agent-controlled display titles are NEVER trusted for auto-approval. A call
// through the agent's own MCP tool is decided by its server alone.
func DecidePermissionAnswer(f PermissionAnswerFacts) PermissionAnswerDecision {
	if isPreApprovedMCPRequest(f) {
		for _, option := range f.Options {
			if option.Kind == "allow_once" && option.OptionID != "" {
				return PermissionAnswerDecision{
					Kind:     PermissionAnswerAllowOnce,
					OptionID: option.OptionID,
					Reason:   "permission request pre-approved via structured Conduit MCP server identity",
				}
			}
		}
	}
	for _, option := range f.Options {
		if option.Kind == "reject_once" && option.OptionID != "" {
			return PermissionAnswerDecision{
				Kind:     PermissionAnswerRejectOnce,
				OptionID: option.OptionID,
				Reason:   "permission request rejected once under the deny policy",
			}
		}
	}
	return PermissionAnswerDecision{
		Kind:   PermissionAnswerCancelled,
		Reason: "no reject_once option was offered; answered cancelled",
	}
}

func isPreApprovedMCPRequest(f PermissionAnswerFacts) bool {
	if len(f.AllowedMCPServers) == 0 {
		return false
	}
	if f.DispatchedMCPServer != "" {
		return slices.Contains(f.AllowedMCPServers, f.DispatchedMCPServer)
	}
	switch strings.ToLower(strings.TrimSpace(f.ToolKind)) {
	case "execute", "edit", "write", "delete", "move", "fetch", "read", "search":
		return false
	}
	server := strings.ToLower(strings.TrimSpace(f.StructuredMCPServer))
	if server == "" {
		return false
	}
	for _, allowed := range f.AllowedMCPServers {
		if name := strings.ToLower(strings.TrimSpace(allowed)); name != "" && server == name {
			return true
		}
	}
	return false
}

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/mcp"
	mcprules "github.com/MartinAndreev/conduit/internal/mcp/rules"
)

const toolHarnessPermission = mcp.ToolName("conduit_harness_permission")

func collabTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolAskBot,
				Description:        "Ask another bot in the current thread a structured question.",
				RequiredCapability: mcp.CapCollabAskBot,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"target_bot":{"type":"string"},
						"question":{"type":"string"},
						"context_summary":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["target_bot","question"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.BotMessenger != nil },
			Execute:       handleAskBot,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolRequestApproval,
				Description:        "Create a hash-bound human approval request card for a supported approval-gated Conduit MCP tool that this bot is permitted to call (e.g. PR comment, PM update, worktree delete, schedule edit). Does NOT bypass harness Bash/sandbox permissions.",
				RequiredCapability: mcp.CapApprovalRequest,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"action_tool":{"type":"string"},
						"action_arguments":{"type":"object"},
						"rationale":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["action_tool","action_arguments"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.ApprovalGate != nil },
			Execute:       handleRequestApproval,
		},
	}
}

func handleAskBot(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.BotMessenger == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		TargetBot      string `json:"target_bot"`
		Question       string `json:"question"`
		ContextSummary string `json:"context_summary"`
		ProjectID      string `json:"project_id"`
		ThreadID       string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.TargetBot) == "" || strings.TrimSpace(args.Question) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "target_bot and question are required"}
	}
	red := ports.redactor()
	return ports.BotMessenger.AskBot(ctx, AskBotRequest{
		ProjectID:      lease.ProjectID,
		ThreadID:       lease.ThreadID,
		FromBotID:      lease.BotID,
		TargetBot:      strings.TrimSpace(args.TargetBot),
		Question:       red.Redact(args.Question).Text,
		ContextSummary: red.Redact(args.ContextSummary).Text,
	})
}

func handleRequestApproval(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.ApprovalGate == nil {
		return nil, mcp.ErrApprovalGateUnavailable
	}
	var args struct {
		ActionTool      string          `json:"action_tool"`
		ActionArguments json.RawMessage `json:"action_arguments"`
		Rationale       string          `json:"rationale"`
		ProjectID       string          `json:"project_id"`
		ThreadID        string          `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	actionTool := mcp.ToolName(strings.TrimSpace(args.ActionTool))
	if actionTool == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "action_tool is required"}
	}
	if actionTool == mcp.ToolPRMerge || actionTool == toolHarnessPermission {
		return nil, mcp.ErrForbiddenTool
	}

	var (
		actionArgs = args.ActionArguments
		rationale  = strings.TrimSpace(args.Rationale)
	)
	if ports.ApprovalTargetLookup != nil {
		targetEntry, ok := ports.ApprovalTargetLookup(actionTool)
		if !ok {
			return nil, &ToolError{
				Code:    "unsupported_approval_tool",
				Message: formatUnsupportedApprovalToolMessage(actionTool, ports, lease, "is not a registered Conduit approval tool"),
			}
		}

		hints := targetEntry.TargetHints(args.ActionArguments)
		targetDec := mcprules.DecideMCPCall(mcprules.MCPCallFacts{
			Now:                               ports.now(),
			Tool:                              targetEntry.Spec,
			LeaseFound:                        true,
			LeaseExpiresAt:                    lease.ExpiresAt,
			LeaseRole:                         lease.Role,
			LeaseScopeKind:                    lease.ScopeKind,
			LeaseProjectID:                    lease.ProjectID,
			LeaseThreadID:                     lease.ThreadID,
			LeaseWorktreeID:                   lease.WorktreeID,
			LeaseAllowedCapabilities:          lease.AllowedCapabilities,
			LeaseDeniedCapabilities:           lease.DeniedCapabilities,
			LeaseApprovalRequiredCapabilities: lease.ApprovalRequiredCapabilities,
			RequireActiveTurn:                 false,
			RequestedProjectID:                hints.ProjectID,
			RequestedThreadID:                 hints.ThreadID,
			RequestedWorktreeID:               hints.WorktreeID,
		})
		switch targetDec.Kind {
		case mcprules.CallApprovalRequired:
			// Authorized approval-gated tool for this lease.
		case mcprules.CallAllowed:
			return nil, &ToolError{
				Code:    "approval_not_required",
				Message: fmt.Sprintf("tool %s is not approval-gated for this role; call it directly instead of conduit_request_approval", actionTool),
			}
		default:
			return nil, &ToolError{
				Code:    targetDec.Code,
				Message: fmt.Sprintf("bot is not permitted to request approval for %s: %s", actionTool, targetDec.Reason),
			}
		}

		if inspector, ok := ports.ApprovalGate.(ApprovalConnectorInspector); ok {
			if !inspector.HasConnector(actionTool) {
				return nil, &ToolError{
					Code:    "connector_unavailable",
					Message: formatUnsupportedApprovalToolMessage(actionTool, ports, lease, "has no configured approval connector"),
				}
			}
		}

		if targetEntry.ValidateApprovalArgs != nil {
			cleaned, validatedRationale, valErr := targetEntry.ValidateApprovalArgs(args.ActionArguments)
			if valErr != nil {
				return nil, valErr
			}
			actionArgs = cleaned
			if rationale == "" {
				rationale = strings.TrimSpace(validatedRationale)
			}
		}
	}

	return RequestApprovalForCall(ctx, ports, lease, actionTool, actionArgs, rationale)
}

func formatUnsupportedApprovalToolMessage(requested mcp.ToolName, ports Ports, lease mcp.SessionLease, reason string) string {
	allowed := allowedApprovalToolsForLease(ports, lease)
	if len(allowed) == 0 {
		return fmt.Sprintf("tool %q %s (no approval-gated tools are currently configured for this bot)", requested, reason)
	}
	return fmt.Sprintf("tool %q %s; supported approval tools for this bot: %s", requested, reason, strings.Join(allowed, ", "))
}

func allowedApprovalToolsForLease(ports Ports, lease mcp.SessionLease) []string {
	if ports.ApprovalTargetList == nil {
		return nil
	}
	inspector, hasInspector := ports.ApprovalGate.(ApprovalConnectorInspector)
	now := ports.now()
	var names []string
	for _, entry := range ports.ApprovalTargetList() {
		name := entry.Spec.Name
		if name == "" || name == mcp.ToolPRMerge || name == toolHarnessPermission {
			continue
		}
		if hasInspector && !inspector.HasConnector(name) {
			continue
		}
		dec := mcprules.DecideMCPCall(mcprules.MCPCallFacts{
			Now:                               now,
			Tool:                              entry.Spec,
			LeaseFound:                        true,
			LeaseExpiresAt:                    lease.ExpiresAt,
			LeaseRole:                         lease.Role,
			LeaseScopeKind:                    lease.ScopeKind,
			LeaseProjectID:                    lease.ProjectID,
			LeaseThreadID:                     lease.ThreadID,
			LeaseWorktreeID:                   lease.WorktreeID,
			LeaseAllowedCapabilities:          lease.AllowedCapabilities,
			LeaseDeniedCapabilities:           lease.DeniedCapabilities,
			LeaseApprovalRequiredCapabilities: lease.ApprovalRequiredCapabilities,
			RequireActiveTurn:                 false,
		})
		if dec.Kind == mcprules.CallApprovalRequired {
			names = append(names, string(name))
		}
	}
	slices.Sort(names)
	return names
}

package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/MartinAndreev/conduit/internal/mcp"
)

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
				Description:        "Create a hash-bound human approval request card for an external or sensitive action.",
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
	if actionTool == mcp.ToolPRMerge {
		return nil, mcp.ErrForbiddenTool
	}
	return RequestApprovalForCall(ctx, ports, lease, actionTool, args.ActionArguments, args.Rationale)
}

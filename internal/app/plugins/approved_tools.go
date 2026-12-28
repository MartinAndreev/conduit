package plugins

import (
	"context"
	"encoding/json"
	"fmt"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

// WriteToolNames returns the tools that run only from an approved card.
func (s *Service) WriteToolNames() []domainmcp.ToolName {
	var names []domainmcp.ToolName
	for _, tool := range s.AgentTools() {
		if tool.Access != domain.AccessRead {
			names = append(names, domainmcp.ToolName(tool.Name))
		}
	}
	return names
}

// ToolApprovalExecutor runs the tool of a card that a person approved, with
// exactly the arguments on the card.
func (s *Service) ToolApprovalExecutor() domainapprovals.ActionExecutor {
	return domainapprovals.ExecutorFunc(func(ctx context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
		// Closing the window after the approval must not cut the change in half.
		// The timeout of the tool still ends the call.
		answer, err := s.CallAgentTool(context.WithoutCancel(ctx), domain.AgentToolCall{
			Name:      string(card.ToolName),
			Arguments: json.RawMessage(card.CanonicalArgsJSON),
			Access:    domain.AccessWrite,
		})
		if err != nil {
			return domainapprovals.ActionExecutionResult{}, err
		}
		summary := fmt.Sprintf("%s of plugin %s is done", answer.Tool, answer.PluginID)
		output, err := json.Marshal(answer)
		if err != nil || len(output) > domainapprovals.MaxResultJSONBytes {
			output, _ = json.Marshal(map[string]any{"summary": summary, "status": "ok", "note": "the answer is too large to keep"})
		}
		return domainapprovals.ActionExecutionResult{OutputJSON: string(output), Summary: summary}, nil
	})
}

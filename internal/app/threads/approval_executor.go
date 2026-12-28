package threads

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// WorktreeDeleteApprovalExecutor returns a concrete ActionExecutor for
// mcp.ToolWorktreeDelete so 1-click human approval cards execute protected
// worktree deletion strictly within card.ProjectID.
func (s *Service) WorktreeDeleteApprovalExecutor() domainapprovals.ActionExecutor {
	return domainapprovals.ExecutorFunc(func(ctx context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
		if card.ToolName != domainmcp.ToolWorktreeDelete {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: unexpected tool %s", domainapprovals.ErrInvalidRequest, card.ToolName)
		}
		var args struct {
			WorktreeID string `json:"worktree_id"`
			Branch     string `json:"branch"`
			Force      bool   `json:"force"`
		}
		if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &args); err != nil {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("decode worktree delete approval args: %w", err)
		}
		wtID := strings.TrimSpace(args.WorktreeID)
		if wtID == "" {
			return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: worktree_id is required", domainapprovals.ErrInvalidRequest)
		}
		res, err := s.DeleteWorktree(ctx, DeleteWorktreeRequest{
			ProjectID:      card.ProjectID,
			WorktreeID:     wtID,
			HumanConfirmed: true, // Approval card decision IS explicit human confirmation.
			DeleteBranch:   args.Force,
		})
		if err != nil {
			return domainapprovals.ActionExecutionResult{}, err
		}
		outJSON, err := json.Marshal(res)
		if err != nil {
			return domainapprovals.ActionExecutionResult{}, err
		}
		return domainapprovals.ActionExecutionResult{
			OutputJSON: string(outJSON),
			Summary:    fmt.Sprintf("Deleted worktree %s (detached_prs=%d)", wtID, res.DetachedPRs),
		}, nil
	})
}

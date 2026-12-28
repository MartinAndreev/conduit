package terminal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
)

// TerminalRunApprovalExecutor executes human-approved `conduit_terminal_run`
// actions strictly inside a dedicated bot-owned scrubbed PTY tab bound to the
// approved project/thread/worktree.
func (s *Service) TerminalRunApprovalExecutor() domainapprovals.ActionExecutor {
	return terminalRunApprovalExecutor{svc: s}
}

type terminalRunApprovalExecutor struct {
	svc *Service
}

func (e terminalRunApprovalExecutor) ExecuteApprovedAction(
	ctx context.Context,
	card domainapprovals.ApprovalCard,
) (domainapprovals.ActionExecutionResult, error) {
	var args struct {
		TerminalID string `json:"terminal_id,omitempty"`
		WorktreeID string `json:"worktree_id,omitempty"`
		TabName    string `json:"tab_name,omitempty"`
		Command    string `json:"command"`
		Raw        bool   `json:"raw,omitempty"`
		WaitMS     *int   `json:"wait_ms,omitempty"`
		TailLines  int    `json:"tail_lines,omitempty"`
	}
	if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &args); err != nil {
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("invalid approved terminal_run payload: %w", err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("approved terminal_run command is empty")
	}

	worktreeID := strings.TrimSpace(args.WorktreeID)
	tid := domain.ID(strings.TrimSpace(args.TerminalID))
	if tid == "" {
		existing := e.svc.ListTerminals(ctx, ListFilter{
			ProjectID:  card.ProjectID,
			WorktreeID: worktreeID,
		})
		for _, tab := range existing {
			if tab.OwnerActor == domain.ActorBot && tab.SharedWithBots && tab.Status == domain.StatusRunning {
				if args.TabName == "" || strings.EqualFold(tab.Name, strings.TrimSpace(args.TabName)) {
					tid = tab.ID
					break
				}
			}
		}
		if tid == "" {
			shared := true
			sess, err := e.svc.CreateTerminal(ctx, CreateRequest{
				ProjectID:      card.ProjectID,
				ThreadID:       card.ThreadID,
				WorktreeID:     worktreeID,
				Name:           args.TabName,
				OwnerActor:     domain.ActorBot,
				SharedWithBots: &shared,
			})
			if err != nil {
				return domainapprovals.ActionExecutionResult{}, err
			}
			tid = sess.ID
		}
	}

	payload := args.Command
	if !args.Raw && !strings.HasSuffix(payload, "\n") && !strings.HasSuffix(payload, "\r") {
		payload += "\n"
	}
	sess, err := e.svc.WriteInput(ctx, WriteInputRequest{
		TerminalID: tid,
		Data:       payload,
		Actor:      domain.ActorBot,
		BotID:      card.BotID,
		ProjectID:  card.ProjectID,
		WorktreeID: worktreeID,
	})
	if err != nil {
		return domainapprovals.ActionExecutionResult{}, err
	}

	waitMS := 350
	if args.WaitMS != nil {
		waitMS = *args.WaitMS
	}
	if waitMS < 0 {
		waitMS = 0
	}
	if waitMS > 10000 {
		waitMS = 10000
	}
	if waitMS > 0 {
		timer := time.NewTimer(time.Duration(waitMS) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return domainapprovals.ActionExecutionResult{}, ctx.Err()
		case <-timer.C:
		}
	}

	tailLines := args.TailLines
	if tailLines <= 0 {
		tailLines = 80
	}
	if tailLines > 500 {
		tailLines = 500
	}
	snap, err := e.svc.ReadOutput(ctx, ReadOutputRequest{
		TerminalID: tid,
		TailLines:  tailLines,
		MaxBytes:   48 * 1024,
		Actor:      domain.ActorBot,
		ProjectID:  card.ProjectID,
		WorktreeID: worktreeID,
	})
	if err != nil {
		return domainapprovals.ActionExecutionResult{}, err
	}

	outJSON, _ := json.Marshal(map[string]any{
		"terminal_id": tid,
		"name":        sess.Name,
		"status":      snap.Status,
		"exit_code":   snap.ExitCode,
		"output":      snap.Content,
		"truncated":   snap.Truncated,
	})
	cmdSummary := strings.TrimSpace(args.Command)
	if len(cmdSummary) > 80 {
		cmdSummary = cmdSummary[:80] + "…"
	}
	return domainapprovals.ActionExecutionResult{
		Summary:    fmt.Sprintf("Executed approved command in terminal %s: %s", sess.Name, cmdSummary),
		OutputJSON: string(outJSON),
	}, nil
}

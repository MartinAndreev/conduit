package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	"github.com/MartinAndreev/conduit/internal/mcp"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
)

// TerminalPort is the consumer-side port satisfied by internal/app/terminal.Service
// for shared per-worktree PTY terminal access by authorized bots.
type TerminalPort interface {
	CreateTerminal(ctx context.Context, req appterminal.CreateRequest) (domain.Session, error)
	ListTerminals(ctx context.Context, filter appterminal.ListFilter) []domain.Session
	WriteInput(ctx context.Context, req appterminal.WriteInputRequest) (domain.Session, error)
	ReadOutput(ctx context.Context, req appterminal.ReadOutputRequest) (domain.ReadSnapshot, error)
}

func terminalTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolTerminalList,
				Description:        "List active shared PTY terminal tabs in the current project/worktree.",
				RequiredCapability: mcp.CapTerminalRead,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"properties": {
						"worktree_id": {"type": "string", "description": "Optional worktree ID filter (defaults to bound lease worktree)."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Terminals != nil },
			Execute:       execTerminalList,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolTerminalRead,
				Description:        "Read recent ANSI-cleaned output lines from a shared PTY terminal tab in this project/worktree.",
				RequiredCapability: mcp.CapTerminalRead,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["terminal_id"],
					"properties": {
						"terminal_id": {"type": "string", "description": "Terminal tab ID from conduit_terminal_list."},
						"tail_lines": {"type": "integer", "minimum": 1, "maximum": 500, "description": "Number of recent lines to return (default 120)."}
					}
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Terminals != nil },
			Execute:       execTerminalRead,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolTerminalRun,
				Description:        "Run a command in a dedicated bot-owned scrubbed PTY terminal tab (requires human approval by default).",
				RequiredCapability: mcp.CapTerminalExec,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type": "object",
					"required": ["command"],
					"properties": {
						"terminal_id": {"type": "string", "description": "Existing bot-owned terminal ID. If omitted, reuses an active bot tab or creates a new scrubbed bot tab."},
						"tab_name": {"type": "string", "description": "Optional tab name when creating a new bot tab (e.g. 'tests', 'dev-server')."},
						"command": {"type": "string", "description": "Shell command to send (a trailing newline is appended automatically unless raw=true)."},
						"raw": {"type": "boolean", "description": "Send command bytes verbatim without appending a newline (e.g. Ctrl+C '\\u0003')."},
						"wait_ms": {"type": "integer", "minimum": 0, "maximum": 10000, "description": "Milliseconds to wait before capturing output tail (default 350, max 10000)."},
						"tail_lines": {"type": "integer", "minimum": 1, "maximum": 500, "description": "Lines of output to return (default 80)."}
					}
				}`),
			},
			PortAvailable:        func(p Ports) bool { return p.Terminals != nil },
			ValidateApprovalArgs: validateTerminalRunApprovalArgs,
			Execute:              execTerminalRun,
		},
	}
}

func execTerminalList(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		WorktreeID string `json:"worktree_id"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
		}
	}
	wtID := strings.TrimSpace(args.WorktreeID)
	if lease.WorktreeID != "" {
		wtID = lease.WorktreeID
	}
	all := ports.Terminals.ListTerminals(ctx, appterminal.ListFilter{
		ProjectID:  lease.ProjectID,
		WorktreeID: wtID,
	})
	visible := make([]domain.Session, 0, len(all))
	for _, s := range all {
		if s.SharedWithBots {
			visible = append(visible, s)
		}
	}
	return map[string]any{
		"terminals": visible,
		"count":     len(visible),
	}, nil
}

func execTerminalRead(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TerminalID string `json:"terminal_id"`
		TailLines  int    `json:"tail_lines"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	tid := domain.ID(strings.TrimSpace(args.TerminalID))
	if tid == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "terminal_id is required"}
	}
	tailLines := args.TailLines
	if tailLines <= 0 {
		tailLines = 120
	}
	if tailLines > 500 {
		tailLines = 500
	}

	snap, err := ports.Terminals.ReadOutput(ctx, appterminal.ReadOutputRequest{
		TerminalID: tid,
		TailLines:  tailLines,
		MaxBytes:   48 * 1024,
		Actor:      domain.ActorBot,
		ProjectID:  lease.ProjectID,
		WorktreeID: lease.WorktreeID,
	})
	if err != nil {
		return nil, mapTerminalToolError(err)
	}
	res := ports.redactor().Redact(snap.Content)
	snap.Content = res.Text
	return snap, nil
}

func execTerminalRun(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		TerminalID string `json:"terminal_id"`
		TabName    string `json:"tab_name"`
		Command    string `json:"command"`
		Raw        bool   `json:"raw"`
		WaitMS     *int   `json:"wait_ms"`
		TailLines  int    `json:"tail_lines"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	if args.Command == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "command is required"}
	}

	tid := domain.ID(strings.TrimSpace(args.TerminalID))
	var createdNew bool
	if tid == "" {
		existing := ports.Terminals.ListTerminals(ctx, appterminal.ListFilter{
			ProjectID:  lease.ProjectID,
			WorktreeID: lease.WorktreeID,
		})
		for _, s := range existing {
			if s.OwnerActor == domain.ActorBot && s.SharedWithBots && s.Status == domain.StatusRunning {
				if args.TabName == "" || strings.EqualFold(s.Name, strings.TrimSpace(args.TabName)) {
					tid = s.ID
					break
				}
			}
		}
		if tid == "" {
			shared := true
			sess, err := ports.Terminals.CreateTerminal(ctx, appterminal.CreateRequest{
				ProjectID:      lease.ProjectID,
				ThreadID:       lease.ThreadID,
				WorktreeID:     lease.WorktreeID,
				Name:           args.TabName,
				OwnerActor:     domain.ActorBot,
				SharedWithBots: &shared,
			})
			if err != nil {
				return nil, mapTerminalToolError(err)
			}
			tid = sess.ID
			createdNew = true
		}
	}

	payload := args.Command
	if !args.Raw && !strings.HasSuffix(payload, "\n") && !strings.HasSuffix(payload, "\r") {
		payload += "\n"
	}

	sess, err := ports.Terminals.WriteInput(ctx, appterminal.WriteInputRequest{
		TerminalID: tid,
		Data:       payload,
		Actor:      domain.ActorBot,
		BotID:      lease.BotID,
		ProjectID:  lease.ProjectID,
		WorktreeID: lease.WorktreeID,
	})
	if err != nil {
		return nil, mapTerminalToolError(err)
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
			return nil, ctx.Err()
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

	snap, err := ports.Terminals.ReadOutput(ctx, appterminal.ReadOutputRequest{
		TerminalID: tid,
		TailLines:  tailLines,
		MaxBytes:   48 * 1024,
		Actor:      domain.ActorBot,
		ProjectID:  lease.ProjectID,
		WorktreeID: lease.WorktreeID,
	})
	if err != nil {
		return nil, mapTerminalToolError(err)
	}
	res := ports.redactor().Redact(snap.Content)
	return map[string]any{
		"terminal_id": tid,
		"name":        sess.Name,
		"created":     createdNew,
		"status":      snap.Status,
		"exit_code":   snap.ExitCode,
		"last_seq":    snap.LastSeq,
		"output":      res.Text,
		"truncated":   snap.Truncated,
	}, nil
}

func validateTerminalRunApprovalArgs(rawArgs json.RawMessage) (json.RawMessage, string, error) {
	var args struct {
		TerminalID string `json:"terminal_id,omitempty"`
		TabName    string `json:"tab_name,omitempty"`
		Command    string `json:"command"`
		Raw        bool   `json:"raw,omitempty"`
		WaitMS     *int   `json:"wait_ms,omitempty"`
		TailLines  int    `json:"tail_lines,omitempty"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: err.Error()}
	}
	if strings.TrimSpace(args.Command) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "command is required"}
	}
	canonical, err := json.Marshal(args)
	if err != nil {
		return nil, "", err
	}
	summary := strings.TrimSpace(args.Command)
	if len(summary) > 120 {
		summary = summary[:120] + "…"
	}
	return canonical, "Run terminal command in scrubbed bot PTY: " + summary, nil
}

func mapTerminalToolError(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return &ToolError{Code: "terminal_not_found", Message: err.Error()}
	case errors.Is(err, domain.ErrClosed):
		return &ToolError{Code: "terminal_closed", Message: err.Error()}
	case errors.Is(err, domain.ErrCrossProjectAccess):
		return &ToolError{Code: "cross_project_denied", Message: err.Error()}
	case errors.Is(err, domain.ErrBotAccessDenied):
		return &ToolError{Code: "terminal_access_denied", Message: err.Error()}
	case errors.Is(err, domain.ErrLimitReached):
		return &ToolError{Code: "terminal_limit_reached", Message: err.Error()}
	case errors.Is(err, domain.ErrInvalidWorkingDir):
		return &ToolError{Code: "invalid_working_dir", Message: err.Error()}
	default:
		return err
	}
}

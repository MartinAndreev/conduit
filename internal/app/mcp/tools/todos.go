package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectsvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
)

func todoTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolReadTodo,
				Description:        "Read the TODO list and latest handover checkpoint for the current thread.",
				RequiredCapability: mcp.CapTodoRead,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"statuses":{"type":"array","items":{"type":"string"}},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.TodoStore != nil },
			Execute:       handleReadTodo,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolUpdateTodo,
				Description:        "Create, update, or reorder TODO items in the current thread.",
				RequiredCapability: mcp.CapTodoWrite,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"action":{"type":"string","enum":["create","update","reorder"]},
						"id":{"type":"string"},
						"title":{"type":"string"},
						"details":{"type":"string"},
						"status":{"type":"string"},
						"ordinal":{"type":"integer"},
						"blocker_reason":{"type":"string"},
						"expected_version":{"type":"integer"},
						"ordered_ids":{"type":"array","items":{"type":"string"}},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["action"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.ProjectWriter != nil },
			Execute:       handleUpdateTodo,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolAppendHandover,
				Description:        "Append a handover checkpoint to the current thread for seamless bot/agent handoff.",
				RequiredCapability: mcp.CapHandoverWrite,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"summary":{"type":"string"},
						"current_state":{"type":"string"},
						"next_step":{"type":"string"},
						"open_risks":{"type":"string"},
						"branch_name":{"type":"string"},
						"commit_sha":{"type":"string"},
						"last_verification_id":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"},
						"worktree_id":{"type":"string"}
					},
					"required":["summary","current_state","next_step"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.ProjectWriter != nil },
			Execute:       handleAppendHandover,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolGetThreadContext,
				Description:        "Load bounded TODOs, latest handover, recent verifications, and thread notes for the current thread.",
				RequiredCapability: mcp.CapTodoRead,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"todo_limit":{"type":"integer","minimum":1,"maximum":100},
						"verification_limit":{"type":"integer","minimum":1,"maximum":50},
						"note_limit":{"type":"integer","minimum":1,"maximum":50},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.TodoStore != nil },
			Execute:       handleGetThreadContext,
		},
	}
}

func handleReadTodo(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.TodoStore == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Statuses  []string `json:"statuses"`
		ProjectID string   `json:"project_id"`
		ThreadID  string   `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	filter := projectstate.TodoFilter{}
	for _, s := range args.Statuses {
		filter.Statuses = append(filter.Statuses, projectstate.TodoStatus(strings.TrimSpace(s)))
	}
	todos, err := ports.TodoStore.ListByThread(ctx, lease.ProjectID, lease.ThreadID, filter)
	if err != nil {
		return nil, err
	}
	var latest *projectstate.Handover
	if ports.HandoverStore != nil {
		h, herr := ports.HandoverStore.GetLatest(ctx, lease.ProjectID, lease.ThreadID)
		if herr == nil {
			latest = &h
		} else if !errors.Is(herr, projectstate.ErrNotFound) {
			return nil, herr
		}
	}
	return map[string]any{
		"project_id":      lease.ProjectID,
		"thread_id":       lease.ThreadID,
		"todos":           todos,
		"latest_handover": latest,
	}, nil
}

func handleUpdateTodo(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.ProjectWriter == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Action          string   `json:"action"`
		ID              string   `json:"id"`
		Title           string   `json:"title"`
		Details         string   `json:"details"`
		Status          string   `json:"status"`
		Ordinal         int64    `json:"ordinal"`
		BlockerReason   string   `json:"blocker_reason"`
		ExpectedVersion int64    `json:"expected_version"`
		OrderedIDs      []string `json:"ordered_ids"`
		ProjectID       string   `json:"project_id"`
		ThreadID        string   `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	switch args.Action {
	case "create":
		status := projectstate.TodoStatus(strings.TrimSpace(args.Status))
		if status == "" {
			status = projectstate.TodoPending
		}
		res, err := ports.ProjectWriter.CreateTodo(ctx, projectsvc.CreateTodoRequest{
			ProjectID:     lease.ProjectID,
			ThreadID:      lease.ThreadID,
			Ordinal:       args.Ordinal,
			Title:         args.Title,
			Details:       args.Details,
			Status:        status,
			OwnerBotID:    lease.BotID,
			BlockerReason: args.BlockerReason,
			Now:           ports.now(),
		})
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if res.Decision.Kind != projectstate.TodoWriteAllowed {
			return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
		}
		return map[string]any{"todo": res.Todo}, nil

	case "update":
		if strings.TrimSpace(args.ID) == "" {
			return nil, &ToolError{Code: "invalid_arguments", Message: "update_todo update requires id"}
		}
		res, err := ports.ProjectWriter.UpdateTodo(ctx, projectsvc.UpdateTodoRequest{
			ID:              strings.TrimSpace(args.ID),
			ProjectID:       lease.ProjectID,
			ThreadID:        lease.ThreadID,
			Ordinal:         args.Ordinal,
			Title:           args.Title,
			Details:         args.Details,
			Status:          projectstate.TodoStatus(strings.TrimSpace(args.Status)),
			OwnerBotID:      lease.BotID,
			BlockerReason:   args.BlockerReason,
			ExpectedVersion: args.ExpectedVersion,
			Now:             ports.now(),
		})
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if res.Decision.Kind != projectstate.TodoWriteAllowed {
			return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
		}
		return map[string]any{"todo": res.Todo}, nil

	case "reorder":
		dec, err := ports.ProjectWriter.ReorderTodos(ctx, lease.ProjectID, lease.ThreadID, args.OrderedIDs, ports.now())
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if dec.Kind != projectstate.TodoReorderAllowed {
			return nil, &ToolError{Code: string(dec.Kind), Message: dec.Reason}
		}
		return map[string]any{"reordered": true, "count": len(args.OrderedIDs)}, nil

	default:
		return nil, &ToolError{Code: "invalid_arguments", Message: "action must be create, update, or reorder"}
	}
}

func handleAppendHandover(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.ProjectWriter == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Summary            string `json:"summary"`
		CurrentState       string `json:"current_state"`
		NextStep           string `json:"next_step"`
		OpenRisks          string `json:"open_risks"`
		BranchName         string `json:"branch_name"`
		CommitSHA          string `json:"commit_sha"`
		LastVerificationID string `json:"last_verification_id"`
		ProjectID          string `json:"project_id"`
		ThreadID           string `json:"thread_id"`
		WorktreeID         string `json:"worktree_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	lastVerID := strings.TrimSpace(args.LastVerificationID)
	if lastVerID != "" {
		if ports.VerificationStore == nil {
			return nil, &ToolError{Code: "verification_unverifiable", Message: "cannot validate last_verification_id without verification store"}
		}
		run, err := ports.VerificationStore.GetByID(ctx, lease.ProjectID, lastVerID)
		if err != nil {
			return nil, mapProjectStateErr(err)
		}
		if run.ThreadID != lease.ThreadID {
			return nil, fmt.Errorf("%w: referenced verification run belongs to another thread", mcp.ErrScopeDenied)
		}
		if run.RecordedByActor == projectstate.ActorBot {
			return nil, &ToolError{Code: "self_attested_verification_refused", Message: "bot-recorded verification claims cannot populate last_verification_id"}
		}
	}
	res, err := ports.ProjectWriter.AppendHandover(ctx, projectsvc.AppendHandoverRequest{
		ProjectID:          lease.ProjectID,
		ThreadID:           lease.ThreadID,
		AuthorActor:        projectstate.ActorBot,
		AuthorID:           lease.BotID,
		WorktreeID:         lease.WorktreeID,
		BranchName:         strings.TrimSpace(args.BranchName),
		CommitSHA:          strings.TrimSpace(args.CommitSHA),
		Summary:            args.Summary,
		CurrentState:       args.CurrentState,
		NextStep:           args.NextStep,
		OpenRisks:          args.OpenRisks,
		LastVerificationID: lastVerID,
		Now:                ports.now(),
	})
	if err != nil {
		return nil, mapProjectStateErr(err)
	}
	if res.Decision.Kind != projectstate.HandoverWriteAllowed {
		return nil, &ToolError{Code: string(res.Decision.Kind), Message: res.Decision.Reason}
	}
	return map[string]any{"handover": res.Handover}, nil
}

func handleGetThreadContext(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.TodoStore == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		TodoLimit         int    `json:"todo_limit"`
		VerificationLimit int    `json:"verification_limit"`
		NoteLimit         int    `json:"note_limit"`
		ProjectID         string `json:"project_id"`
		ThreadID          string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	todoLimit := clampLimit(args.TodoLimit, defaultListLimit, maxListLimit)
	verLimit := clampLimit(args.VerificationLimit, 10, 50)
	noteLimit := clampLimit(args.NoteLimit, 10, 50)

	truncated := false
	todos, err := ports.TodoStore.ListByThread(ctx, lease.ProjectID, lease.ThreadID, projectstate.TodoFilter{})
	if err != nil {
		return nil, err
	}
	if len(todos) > todoLimit {
		todos = todos[:todoLimit]
		truncated = true
	}

	var latestHandover *projectstate.Handover
	if ports.HandoverStore != nil {
		h, herr := ports.HandoverStore.GetLatest(ctx, lease.ProjectID, lease.ThreadID)
		if herr == nil {
			latestHandover = &h
		} else if !errors.Is(herr, projectstate.ErrNotFound) {
			return nil, herr
		}
	}

	var verifications []projectstate.VerificationRun
	if ports.VerificationStore != nil {
		runs, verr := ports.VerificationStore.List(ctx, projectstate.VerificationFilter{
			ProjectID: lease.ProjectID,
			ThreadID:  lease.ThreadID,
			Limit:     verLimit + 1,
		})
		if verr != nil {
			return nil, verr
		}
		if len(runs) > verLimit {
			runs = runs[:verLimit]
			truncated = true
		}
		verifications = runs
	}

	var notes []projectstate.Note
	if ports.NoteStore != nil {
		list, nerr := ports.NoteStore.List(ctx, projectstate.NoteFilter{
			ProjectID: lease.ProjectID,
			ThreadID:  lease.ThreadID,
			Limit:     noteLimit + 1,
		})
		if nerr != nil {
			return nil, nerr
		}
		if len(list) > noteLimit {
			list = list[:noteLimit]
			truncated = true
		}
		notes = list
	}

	return map[string]any{
		"project_id":           lease.ProjectID,
		"thread_id":            lease.ThreadID,
		"todos":                todos,
		"latest_handover":      latestHandover,
		"recent_verifications": verifications,
		"thread_notes":         notes,
		"truncated":            truncated,
	}, nil
}

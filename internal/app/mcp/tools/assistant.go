package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/mcp"
)

// AssistantOrchestratorPort is the consumer-side port satisfied by
// internal/app/assistant.Service for @assistant's immediate orchestrator MCP tools.
type AssistantOrchestratorPort interface {
	SummarizeThread(ctx context.Context, projectID, threadID string, messageLimit int) (appassistant.SummarizeThreadResult, error)
	PingBot(ctx context.Context, req appassistant.PingBotRequest) (appassistant.PingBotResult, error)
	PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domainchat.ThreadSettings, int, error)
	ResumeThread(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	DeferTask(ctx context.Context, req appassistant.DeferTaskRequest) (domainassistant.DeferredTask, error)
	ListDeferredTasks(ctx context.Context, filter domainassistant.DeferredTaskFilter) ([]domainassistant.DeferredTask, error)
	CancelDeferredTask(ctx context.Context, id, reason string) (domainassistant.DeferredTask, error)
}

func assistantTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolSummarizeThread,
				Description:        "Summarize the current thread's group chat messages, pause state, and pending deferred tasks (strictly excludes Private DMs).",
				RequiredCapability: mcp.CapThreadSummarize,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"message_limit":{"type":"integer","minimum":1,"maximum":200},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handleSummarizeThread,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPingBot,
				Description:        "Send an immediate reminder or ping to another bot in the current thread's group chat.",
				RequiredCapability: mcp.CapCollabPingBot,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"target_bot":{"type":"string"},
						"message":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["target_bot","message"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handlePingBot,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPauseThread,
				Description:        "Immediately pause bot turns and bot-to-bot hops in the current thread.",
				RequiredCapability: mcp.CapThreadPause,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"reason":{"type":"string"},
						"cancel_active":{"type":"boolean"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handlePauseThread,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolResumeThread,
				Description:        "Resume bots in the current thread and release any deferred tasks waiting for resume.",
				RequiredCapability: mcp.CapThreadPause,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handleResumeThread,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolDeferTask,
				Description:        "Schedule a deferred chat task in the current thread (e.g. after @coder finishes, run @reviewer, or run at a specific time/delay).",
				RequiredCapability: mcp.CapChatDeferTask,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"trigger_kind":{"type":"string","enum":["after_bot_turn","at_time"]},
						"trigger_bot":{"type":"string"},
						"run_at":{"type":"string"},
						"delay_seconds":{"type":"integer","minimum":1},
						"target_bot":{"type":"string"},
						"prompt":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["trigger_kind","target_bot","prompt"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handleDeferTask,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolListDeferredTasks,
				Description:        "List deferred chat tasks for the current thread.",
				RequiredCapability: mcp.CapChatDeferTask,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"statuses":{"type":"array","items":{"type":"string"}},
						"limit":{"type":"integer","minimum":1,"maximum":100},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handleListDeferredTasks,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolCancelDeferredTask,
				Description:        "Cancel a pending or waiting deferred chat task in the current thread.",
				RequiredCapability: mcp.CapChatDeferTask,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"task_id":{"type":"string"},
						"reason":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["task_id"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Assistant != nil },
			Execute:       handleCancelDeferredTask,
		},
	}
}

func externalApprovalTools() []ToolEntry {
	neverExecuteDirectly := func(_ context.Context, _ Ports, _ mcp.SessionLease, _ json.RawMessage) (any, error) {
		return nil, mcp.ErrApprovalGateUnavailable
	}
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPRComment,
				Description:        "Request human 1-click approval to post a comment on an external pull request (never executes without approval).",
				RequiredCapability: mcp.CapPRComment,
				Scope:              mcp.ToolScopeProject,
				RequiresApproval:   true,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"provider":{"type":"string","enum":["github","gitlab"]},
						"repo":{"type":"string"},
						"pr_id":{"type":"string"},
						"comment_id":{"type":"string"},
						"body":{"type":"string"},
						"rationale":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["pr_id","body"],
					"additionalProperties":false
				}`),
			},
			PortAvailable:        func(p Ports) bool { return p.ApprovalGate != nil },
			ValidateApprovalArgs: validatePRCommentArgs,
			Execute:              neverExecuteDirectly,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolPMUpdate,
				Description:        "Request human 1-click approval to comment on or update an external PM issue (Linear/Spec Kit/Jira/ClickUp).",
				RequiredCapability: mcp.CapPMWrite,
				Scope:              mcp.ToolScopeProject,
				RequiresApproval:   true,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"provider":{"type":"string","enum":["linear","speckit","jira","clickup"]},
						"issue_id":{"type":"string"},
						"action":{"type":"string","enum":["comment","set_status","update"]},
						"status":{"type":"string"},
						"comment":{"type":"string"},
						"rationale":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["provider","issue_id","action"],
					"additionalProperties":false
				}`),
			},
			PortAvailable:        func(p Ports) bool { return p.ApprovalGate != nil },
			ValidateApprovalArgs: validatePMUpdateArgs,
			Execute:              neverExecuteDirectly,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolWorktreeDelete,
				Description:        "Request human 1-click approval to delete a git worktree.",
				RequiredCapability: mcp.CapWorktreeDelete,
				Scope:              mcp.ToolScopeProject,
				RequiresApproval:   true,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"worktree_id":{"type":"string"},
						"branch":{"type":"string"},
						"force":{"type":"boolean"},
						"rationale":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["worktree_id"],
					"additionalProperties":false
				}`),
			},
			PortAvailable:        func(p Ports) bool { return p.ApprovalGate != nil },
			ValidateApprovalArgs: validateWorktreeDeleteArgs,
			Execute:              neverExecuteDirectly,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolScheduleEdit,
				Description:        "Request human 1-click approval to create, update, pause, or delete a global or project schedule.",
				RequiredCapability: mcp.CapScheduleWrite,
				Scope:              mcp.ToolScopeProject,
				RequiresApproval:   true,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"schedule_id":{"type":"string"},
						"action":{"type":"string","enum":["create","update","pause","resume","delete"]},
						"cron":{"type":"string"},
						"enabled":{"type":"boolean"},
						"rationale":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["schedule_id","action"],
					"additionalProperties":false
				}`),
			},
			PortAvailable:        func(p Ports) bool { return p.ApprovalGate != nil },
			ValidateApprovalArgs: validateScheduleEditArgs,
			Execute:              neverExecuteDirectly,
		},
	}
}

func handleSummarizeThread(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		MessageLimit int    `json:"message_limit"`
		ProjectID    string `json:"project_id"`
		ThreadID     string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	res, err := ports.Assistant.SummarizeThread(ctx, lease.ProjectID, lease.ThreadID, args.MessageLimit)
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return res, nil
}

func handlePingBot(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		TargetBot string `json:"target_bot"`
		Message   string `json:"message"`
		ProjectID string `json:"project_id"`
		ThreadID  string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.TargetBot) == "" || strings.TrimSpace(args.Message) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "target_bot and message are required"}
	}
	res, err := ports.Assistant.PingBot(ctx, appassistant.PingBotRequest{
		ProjectID: lease.ProjectID,
		ThreadID:  lease.ThreadID,
		FromBotID: lease.BotID,
		TargetBot: args.TargetBot,
		Message:   args.Message,
	})
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return res, nil
}

func handlePauseThread(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Reason       string `json:"reason"`
		CancelActive bool   `json:"cancel_active"`
		ProjectID    string `json:"project_id"`
		ThreadID     string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	st, canceled, err := ports.Assistant.PauseThread(ctx, lease.ProjectID, lease.ThreadID, args.Reason, args.CancelActive)
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return map[string]any{"settings": st, "canceled_turns": canceled}, nil
}

func handleResumeThread(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		ProjectID string `json:"project_id"`
		ThreadID  string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	st, err := ports.Assistant.ResumeThread(ctx, lease.ProjectID, lease.ThreadID)
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return map[string]any{"settings": st}, nil
}

func handleDeferTask(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		TriggerKind  string `json:"trigger_kind"`
		TriggerBot   string `json:"trigger_bot"`
		RunAt        string `json:"run_at"`
		DelaySeconds int64  `json:"delay_seconds"`
		TargetBot    string `json:"target_bot"`
		Prompt       string `json:"prompt"`
		ProjectID    string `json:"project_id"`
		ThreadID     string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	var runAt *time.Time
	if strings.TrimSpace(args.RunAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(args.RunAt))
		if err != nil {
			return nil, &ToolError{Code: "invalid_arguments", Message: fmt.Sprintf("run_at must be RFC3339: %v", err)}
		}
		t := parsed.UTC()
		runAt = &t
	}
	task, err := ports.Assistant.DeferTask(ctx, appassistant.DeferTaskRequest{
		ProjectID:        lease.ProjectID,
		ThreadID:         lease.ThreadID,
		RequestedByActor: domainassistant.ActorBot,
		RequestedByID:    lease.BotID,
		TriggerKind:      domainassistant.TriggerKind(strings.TrimSpace(args.TriggerKind)),
		TriggerBotID:     args.TriggerBot,
		RunAt:            runAt,
		DelaySeconds:     args.DelaySeconds,
		TargetBotID:      args.TargetBot,
		Prompt:           args.Prompt,
	})
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return map[string]any{"task": task}, nil
}

func handleListDeferredTasks(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		Statuses  []string `json:"statuses"`
		Limit     int      `json:"limit"`
		ProjectID string   `json:"project_id"`
		ThreadID  string   `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	statuses := make([]domainassistant.TaskStatus, 0, len(args.Statuses))
	for _, s := range args.Statuses {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			statuses = append(statuses, domainassistant.TaskStatus(trimmed))
		}
	}
	tasks, err := ports.Assistant.ListDeferredTasks(ctx, domainassistant.DeferredTaskFilter{
		ProjectID: lease.ProjectID,
		ThreadID:  lease.ThreadID,
		Statuses:  statuses,
		Limit:     clampLimit(args.Limit, defaultListLimit, maxListLimit),
	})
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return map[string]any{"tasks": tasks}, nil
}

func handleCancelDeferredTask(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	if ports.Assistant == nil {
		return nil, mcp.ErrServiceUnavailable
	}
	var args struct {
		TaskID    string `json:"task_id"`
		Reason    string `json:"reason"`
		ProjectID string `json:"project_id"`
		ThreadID  string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.TaskID) == "" {
		return nil, &ToolError{Code: "invalid_arguments", Message: "task_id is required"}
	}
	// Verify task belongs to this lease's project/thread before cancelling.
	tasks, err := ports.Assistant.ListDeferredTasks(ctx, domainassistant.DeferredTaskFilter{
		ProjectID: lease.ProjectID,
		ThreadID:  lease.ThreadID,
		Limit:     100,
	})
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	owned := false
	for _, t := range tasks {
		if t.ID == strings.TrimSpace(args.TaskID) {
			owned = true
			break
		}
	}
	if !owned {
		return nil, &ToolError{Code: "not_found", Message: "deferred task not found in current thread"}
	}
	updated, err := ports.Assistant.CancelDeferredTask(ctx, args.TaskID, args.Reason)
	if err != nil {
		return nil, mapAssistantErr(err)
	}
	return map[string]any{"task": updated}, nil
}

func validatePRCommentArgs(raw json.RawMessage) (json.RawMessage, string, error) {
	var args struct {
		Provider  string `json:"provider,omitempty"`
		Repo      string `json:"repo,omitempty"`
		PRID      string `json:"pr_id"`
		CommentID string `json:"comment_id,omitempty"`
		Body      string `json:"body"`
		Rationale string `json:"rationale,omitempty"`
		ProjectID string `json:"project_id,omitempty"`
		ThreadID  string `json:"thread_id,omitempty"`
	}
	if err := decodeStrictArgs(raw, &args); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(args.PRID) == "" || strings.TrimSpace(args.Body) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "pr_id and body are required"}
	}
	if p := strings.TrimSpace(args.Provider); p != "" && p != "github" && p != "gitlab" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "provider must be github or gitlab"}
	}
	canonical := map[string]any{
		"provider": strings.TrimSpace(args.Provider),
		"pr_id":    strings.TrimSpace(args.PRID),
		"body":     strings.TrimSpace(args.Body),
	}
	if repo := strings.TrimSpace(args.Repo); repo != "" {
		canonical["repo"] = repo
	}
	if cid := strings.TrimSpace(args.CommentID); cid != "" {
		canonical["comment_id"] = cid
	}
	clean, err := json.Marshal(canonical)
	return clean, strings.TrimSpace(args.Rationale), err
}

func validatePMUpdateArgs(raw json.RawMessage) (json.RawMessage, string, error) {
	var args struct {
		Provider  string `json:"provider"`
		IssueID   string `json:"issue_id"`
		Action    string `json:"action"`
		Status    string `json:"status,omitempty"`
		Comment   string `json:"comment,omitempty"`
		Rationale string `json:"rationale,omitempty"`
		ProjectID string `json:"project_id,omitempty"`
		ThreadID  string `json:"thread_id,omitempty"`
	}
	if err := decodeStrictArgs(raw, &args); err != nil {
		return nil, "", err
	}
	provider := strings.TrimSpace(args.Provider)
	action := strings.TrimSpace(args.Action)
	if provider != "linear" && provider != "speckit" && provider != "jira" && provider != "clickup" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "provider must be linear, speckit, jira, or clickup"}
	}
	if strings.TrimSpace(args.IssueID) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "issue_id is required"}
	}
	if action != "comment" && action != "set_status" && action != "update" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "action must be comment, set_status, or update"}
	}
	if action == "comment" && strings.TrimSpace(args.Comment) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "comment is required when action is comment"}
	}
	if action == "set_status" && strings.TrimSpace(args.Status) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "status is required when action is set_status"}
	}
	if action == "update" && strings.TrimSpace(args.Status) == "" && strings.TrimSpace(args.Comment) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "status or comment is required when action is update"}
	}
	payload := map[string]any{
		"provider": provider,
		"issue_id": strings.TrimSpace(args.IssueID),
		"action":   action,
	}
	if s := strings.TrimSpace(args.Status); s != "" {
		payload["status"] = s
	}
	if c := strings.TrimSpace(args.Comment); c != "" {
		payload["comment"] = c
	}
	clean, err := json.Marshal(payload)
	return clean, strings.TrimSpace(args.Rationale), err
}

func validateWorktreeDeleteArgs(raw json.RawMessage) (json.RawMessage, string, error) {
	var args struct {
		WorktreeID string `json:"worktree_id"`
		Branch     string `json:"branch,omitempty"`
		Force      bool   `json:"force,omitempty"`
		Rationale  string `json:"rationale,omitempty"`
		ProjectID  string `json:"project_id,omitempty"`
		ThreadID   string `json:"thread_id,omitempty"`
	}
	if err := decodeStrictArgs(raw, &args); err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(args.WorktreeID) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "worktree_id is required"}
	}
	payload := map[string]any{
		"worktree_id": strings.TrimSpace(args.WorktreeID),
		"force":       args.Force,
	}
	if b := strings.TrimSpace(args.Branch); b != "" {
		payload["branch"] = b
	}
	clean, err := json.Marshal(payload)
	return clean, strings.TrimSpace(args.Rationale), err
}

func validateScheduleEditArgs(raw json.RawMessage) (json.RawMessage, string, error) {
	var args struct {
		ScheduleID string `json:"schedule_id"`
		Action     string `json:"action"`
		Cron       string `json:"cron,omitempty"`
		Enabled    *bool  `json:"enabled,omitempty"`
		Rationale  string `json:"rationale,omitempty"`
		ProjectID  string `json:"project_id,omitempty"`
		ThreadID   string `json:"thread_id,omitempty"`
	}
	if err := decodeStrictArgs(raw, &args); err != nil {
		return nil, "", err
	}
	action := strings.TrimSpace(args.Action)
	if strings.TrimSpace(args.ScheduleID) == "" {
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "schedule_id is required"}
	}
	switch action {
	case "create", "update", "pause", "resume", "delete":
	default:
		return nil, "", &ToolError{Code: "invalid_arguments", Message: "action must be create, update, pause, resume, or delete"}
	}
	payload := map[string]any{
		"schedule_id": strings.TrimSpace(args.ScheduleID),
		"action":      action,
	}
	if c := strings.TrimSpace(args.Cron); c != "" {
		payload["cron"] = c
	}
	if args.Enabled != nil {
		payload["enabled"] = *args.Enabled
	}
	clean, err := json.Marshal(payload)
	return clean, strings.TrimSpace(args.Rationale), err
}

func mapAssistantErr(err error) error {
	switch {
	case errors.Is(err, domainassistant.ErrNotFound):
		return &ToolError{Code: "not_found", Message: err.Error()}
	case errors.Is(err, domainassistant.ErrConflict):
		return &ToolError{Code: "conflict", Message: err.Error()}
	case errors.Is(err, domainassistant.ErrLimitReached):
		return &ToolError{Code: "limit_reached", Message: err.Error()}
	case errors.Is(err, domainassistant.ErrInvalidRequest):
		return &ToolError{Code: "invalid_arguments", Message: err.Error()}
	case errors.Is(err, domainchat.ErrPaused):
		return &ToolError{Code: "thread_paused", Message: err.Error()}
	default:
		return err
	}
}

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	"github.com/MartinAndreev/conduit/internal/mcp"
	domainwatchers "github.com/MartinAndreev/conduit/internal/watchers"
)

// WatchersPort is the consumer-side port satisfied by internal/app/watchers.Service
// for CON-31 one-shot agent watchers and self-wake timers.
type WatchersPort interface {
	Create(ctx context.Context, req appwatchers.CreateRequest) (domainwatchers.Watcher, error)
	List(projectID, threadID string, includeClosed bool) []domainwatchers.Watcher
	Cancel(watcherID, reason string) (domainwatchers.Watcher, error)
}

func watcherTools() []ToolEntry {
	return []ToolEntry{
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolWatch,
				Description:        "Register a one-shot wake timer or event watcher in the current thread (timer, pr_ci, bot_turn, or terminal_idle). Automatically wakes the bot when triggered and cleans itself up.",
				RequiredCapability: mcp.CapChatWatch,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"kind":{"type":"string","enum":["timer","pr_ci","bot_turn","terminal_idle"]},
						"prompt":{"type":"string"},
						"target_bot":{"type":"string"},
						"delay_seconds":{"type":"integer","minimum":5,"maximum":86400},
						"run_at":{"type":"string"},
						"ttl_seconds":{"type":"integer","minimum":60,"maximum":86400},
						"pr_number":{"type":"integer","minimum":1},
						"ci_condition":{"type":"string","enum":["finished","passed","failed"]},
						"trigger_bot":{"type":"string"},
						"terminal_id":{"type":"string"},
						"output_pattern":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["kind","prompt"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Watchers != nil },
			Execute:       handleCreateWatcher,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolListWatchers,
				Description:        "List active (or recent) one-shot watchers and wake timers in the current thread.",
				RequiredCapability: mcp.CapChatWatch,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"include_closed":{"type":"boolean"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Watchers != nil },
			Execute:       handleListWatchers,
		},
		{
			Spec: mcp.ToolSpec{
				Name:               mcp.ToolCancelWatcher,
				Description:        "Cancel an active one-shot watcher or wake timer in the current thread.",
				RequiredCapability: mcp.CapChatWatch,
				Scope:              mcp.ToolScopeThread,
				InputSchema: json.RawMessage(`{
					"type":"object",
					"properties":{
						"watcher_id":{"type":"string"},
						"reason":{"type":"string"},
						"project_id":{"type":"string"},
						"thread_id":{"type":"string"}
					},
					"required":["watcher_id"],
					"additionalProperties":false
				}`),
			},
			PortAvailable: func(p Ports) bool { return p.Watchers != nil },
			Execute:       handleCancelWatcher,
		},
	}
}

func handleCreateWatcher(ctx context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Kind          string `json:"kind"`
		Prompt        string `json:"prompt"`
		TargetBot     string `json:"target_bot"`
		DelaySeconds  int    `json:"delay_seconds"`
		RunAt         string `json:"run_at"`
		TTLSeconds    int    `json:"ttl_seconds"`
		PRNumber      int    `json:"pr_number"`
		CICondition   string `json:"ci_condition"`
		TriggerBot    string `json:"trigger_bot"`
		TerminalID    string `json:"terminal_id"`
		OutputPattern string `json:"output_pattern"`
		ProjectID     string `json:"project_id"`
		ThreadID      string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	var runAtPtr *time.Time
	if raw := strings.TrimSpace(args.RunAt); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, &ToolError{Code: "invalid_arguments", Message: "run_at must be RFC3339 timestamp"}
		}
		utc := parsed.UTC()
		runAtPtr = &utc
	}
	w, err := ports.Watchers.Create(ctx, appwatchers.CreateRequest{
		ProjectID:        lease.ProjectID,
		ThreadID:         lease.ThreadID,
		RequestedByBotID: lease.BotID,
		TargetBotID:      args.TargetBot,
		Kind:             domainwatchers.Kind(strings.TrimSpace(args.Kind)),
		Prompt:           args.Prompt,
		DelaySeconds:     args.DelaySeconds,
		RunAt:            runAtPtr,
		TTLSeconds:       args.TTLSeconds,
		PRNumber:         args.PRNumber,
		CICondition:      domainwatchers.CICondition(strings.TrimSpace(args.CICondition)),
		TriggerBotID:     args.TriggerBot,
		TerminalID:       args.TerminalID,
		OutputPattern:    args.OutputPattern,
	})
	if err != nil {
		code := "invalid_arguments"
		if errors.Is(err, domainwatchers.ErrLimitReached) {
			code = "limit_reached"
		}
		return nil, &ToolError{Code: code, Message: err.Error()}
	}
	return map[string]any{"watcher": w}, nil
}

func handleListWatchers(_ context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		IncludeClosed bool   `json:"include_closed"`
		ProjectID     string `json:"project_id"`
		ThreadID      string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	list := ports.Watchers.List(lease.ProjectID, lease.ThreadID, args.IncludeClosed)
	return map[string]any{"watchers": list, "count": len(list)}, nil
}

func handleCancelWatcher(_ context.Context, ports Ports, lease mcp.SessionLease, rawArgs json.RawMessage) (any, error) {
	var args struct {
		WatcherID string `json:"watcher_id"`
		Reason    string `json:"reason"`
		ProjectID string `json:"project_id"`
		ThreadID  string `json:"thread_id"`
	}
	if err := decodeStrictArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	// Ensure watcher belongs to the leased thread before cancelling.
	existing := ports.Watchers.List(lease.ProjectID, lease.ThreadID, true)
	found := false
	for _, w := range existing {
		if w.ID == strings.TrimSpace(args.WatcherID) {
			found = true
			break
		}
	}
	if !found {
		return nil, &ToolError{Code: "not_found", Message: "watcher not found in current thread"}
	}
	w, err := ports.Watchers.Cancel(args.WatcherID, args.Reason)
	if err != nil {
		return nil, &ToolError{Code: "not_found", Message: err.Error()}
	}
	return map[string]any{"watcher": w}, nil
}

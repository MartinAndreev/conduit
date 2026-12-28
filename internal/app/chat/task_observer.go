package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

const EventChatBotTaskUpdated = "chat.bot_task_updated"

type observedBotTask struct {
	TaskID string
	Kind   string // "subagent" | "background_command" | "watcher"
	Title  string
	Detail string
}

type botTaskObserver struct {
	mu    sync.Mutex
	tasks map[string]observedBotTask
}

func newBotTaskObserver() *botTaskObserver {
	return &botTaskObserver{tasks: make(map[string]observedBotTask)}
}

func (o *botTaskObserver) OnToolStarted(ev provider.ToolStartedEvent) (observedBotTask, bool) {
	id := strings.TrimSpace(string(ev.ToolCallID))
	if id == "" {
		return observedBotTask{}, false
	}
	kind, title, detail, ok := classifyToolTask(ev.ToolName, ev.Arguments.Text)
	if !ok {
		return observedBotTask{}, false
	}
	task := observedBotTask{
		TaskID: id,
		Kind:   kind,
		Title:  title,
		Detail: detail,
	}
	_ = lockscope.WithMutexLock(&o.mu, func() error {
		o.tasks[id] = task
		return nil
	})
	return task, true
}

func (o *botTaskObserver) OnToolCompleted(ev provider.ToolCompletedEvent) (observedBotTask, string, bool) {
	id := strings.TrimSpace(string(ev.ToolCallID))
	if id == "" {
		return observedBotTask{}, "", false
	}
	var task observedBotTask
	found := false
	_ = lockscope.WithMutexLock(&o.mu, func() error {
		task, found = o.tasks[id]
		delete(o.tasks, id)
		return nil
	})
	if !found {
		return observedBotTask{}, "", false
	}
	status := "completed"
	if ev.Outcome != provider.ToolSucceeded {
		status = "failed"
	}
	if out := compactLine(ev.Output.Text, 160); out != "" {
		task.Detail = out
	}
	return task, status, true
}

func (o *botTaskObserver) OnCommandStarted(ev provider.CommandStartedEvent) (observedBotTask, bool) {
	id := strings.TrimSpace(string(ev.CommandID))
	if id == "" {
		return observedBotTask{}, false
	}
	cmdLine := strings.TrimSpace(ev.Display.Text)
	if cmdLine == "" && len(ev.Argv) > 0 {
		cmdLine = strings.Join(ev.Argv, " ")
	}
	if cmdLine == "" {
		cmdLine = "shell command"
	}
	task := observedBotTask{
		TaskID: "cmd:" + id,
		Kind:   "background_command",
		Title:  compactLine(cmdLine, 72),
		Detail: compactLine(ev.CWD, 120),
	}
	_ = lockscope.WithMutexLock(&o.mu, func() error {
		o.tasks[task.TaskID] = task
		return nil
	})
	return task, true
}

func (o *botTaskObserver) OnCommandCompleted(ev provider.CommandCompletedEvent) (observedBotTask, string, bool) {
	key := "cmd:" + strings.TrimSpace(string(ev.CommandID))
	var task observedBotTask
	found := false
	_ = lockscope.WithMutexLock(&o.mu, func() error {
		task, found = o.tasks[key]
		delete(o.tasks, key)
		return nil
	})
	if !found {
		return observedBotTask{}, "", false
	}
	status := "completed"
	if ev.ExitCode.Present && ev.ExitCode.Value != 0 {
		status = "failed"
		task.Detail = fmt.Sprintf("exit code %d", ev.ExitCode.Value)
	} else if ev.Signal != "" {
		status = "failed"
		task.Detail = "signal " + ev.Signal
	} else if out := compactLine(ev.Output.Text, 140); out != "" {
		task.Detail = out
	}
	return task, status, true
}

func classifyToolTask(rawName, rawArgs string) (kind, title, detail string, tracked bool) {
	name := strings.TrimSpace(rawName)
	lower := strings.ToLower(name)
	// A plugin chooses the end of its tool names, so they say nothing here.
	if strings.Contains(lower, "plugin__") || strings.Contains(lower, "pluginx__") {
		return "", "", "", false
	}
	// Strip MCP prefix when present (e.g. "mcp__conduit__conduit_watch").
	if idx := strings.LastIndex(lower, "__"); idx >= 0 {
		lower = lower[idx+2:]
	}

	var args map[string]any
	if strings.TrimSpace(rawArgs) != "" {
		_ = json.Unmarshal([]byte(rawArgs), &args)
	}
	argStr := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := args[k]; ok {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}
	argBool := func(keys ...string) bool {
		for _, k := range keys {
			if v, ok := args[k]; ok {
				if b, ok := v.(bool); ok && b {
					return true
				}
			}
		}
		return false
	}

	// 1. Subagent / delegated bot invocations across Claude, Codex, OpenCode, Antigravity.
	isSubagent := lower == "agent" ||
		lower == "task" ||
		lower == "invoke_subagent" ||
		lower == "spawn_agent" ||
		lower == "subagent" ||
		lower == "dispatch_agent" ||
		lower == "conduit_ask_bot" ||
		strings.Contains(lower, "subagent")
	if isSubagent {
		role := argStr("role", "Role", "subagent_type", "TypeName", "target_bot", "agent")
		desc := argStr("description", "Description", "question", "prompt", "Prompt")
		title = "Subagent"
		if role != "" {
			title = role
		} else if desc != "" {
			title = compactLine(desc, 64)
			desc = ""
		}
		return "subagent", compactLine(title, 64), compactLine(desc, 140), true
	}

	// 2. Watchers & deferred self-wake timers.
	if lower == "conduit_watch" || lower == "conduit_defer_task" {
		wk := argStr("kind", "trigger_kind")
		pr := argStr("prompt")
		t := "Watcher"
		if wk != "" {
			t = "Watcher (" + wk + ")"
		}
		return "watcher", t, compactLine(pr, 140), true
	}

	// 3. Background commands & shell runs.
	isBackgroundFlag := argBool("run_in_background", "IsDaemon", "background", "async")
	isShell := lower == "bash" ||
		lower == "run_command" ||
		lower == "conduit_terminal_run" ||
		lower == "shell" ||
		lower == "exec_command"
	if isBackgroundFlag || isShell {
		summary := argStr("toolSummary", "description", "command", "CommandLine", "cmd")
		cmdText := argStr("command", "CommandLine", "cmd")
		if summary == "" {
			summary = name
		}
		if cmdText == summary {
			cmdText = ""
		}
		return "background_command", compactLine(summary, 68), compactLine(cmdText, 140), true
	}

	return "", "", "", false
}

func compactLine(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

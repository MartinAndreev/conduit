package chat

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestBotTaskObserverSubagentsAndBackgroundCommands(t *testing.T) {
	obs := newBotTaskObserver()

	// Claude/Antigravity subagent spawn.
	sub, ok := obs.OnToolStarted(provider.ToolStartedEvent{
		ToolCallID: "tc_sub_1",
		ToolName:   "invoke_subagent",
		Arguments:  provider.BoundedText{Text: `{"Role":"Codebase Researcher","Prompt":"Inspect auth middleware"}`},
	})
	if !ok || sub.Kind != "subagent" || sub.Title != "Codebase Researcher" {
		t.Fatalf("unexpected subagent task: ok=%v task=%+v", ok, sub)
	}

	doneSub, status, ok := obs.OnToolCompleted(provider.ToolCompletedEvent{
		ToolCallID: "tc_sub_1",
		Outcome:    provider.ToolSucceeded,
		Output:     provider.BoundedText{Text: "Found 3 handlers"},
	})
	if !ok || status != "completed" || doneSub.Detail != "Found 3 handlers" {
		t.Fatalf("unexpected subagent completion: ok=%v status=%q task=%+v", ok, status, doneSub)
	}

	// Background shell command.
	cmd, ok := obs.OnToolStarted(provider.ToolStartedEvent{
		ToolCallID: "tc_bg_1",
		ToolName:   "Bash",
		Arguments:  provider.BoundedText{Text: `{"description":"Run race tests","command":"go test -race ./...","run_in_background":true}`},
	})
	if !ok || cmd.Kind != "background_command" || cmd.Title != "Run race tests" {
		t.Fatalf("unexpected bg command task: ok=%v task=%+v", ok, cmd)
	}

	// Ordinary fast Read tool is not surfaced as a background task.
	if _, ok := obs.OnToolStarted(provider.ToolStartedEvent{
		ToolCallID: "tc_read",
		ToolName:   "Read",
		Arguments:  provider.BoundedText{Text: `{"file_path":"README.md"}`},
	}); ok {
		t.Fatal("expected ordinary Read tool to not be classified as subagent/background task")
	}
}

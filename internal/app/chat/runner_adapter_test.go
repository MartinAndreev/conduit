package chat

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/bots"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestCollapsibleCollectorMergesReasoningDeltasAndFinalSnapshot(t *testing.T) {
	c := newCollapsibleCollector()

	// Simulate streaming reasoning deltas followed by a final complete snapshot.
	chunks := []string{"Н", "ям", "ам достъп до worktree", "-а, зат", "ова ще проверя арх", "итектурата."}
	for _, chunk := range chunks {
		c.AddReasoning(provider.TextSegmentUpdate{
			ItemID:    "r-1",
			SegmentID: "s-1",
			Text:      chunk,
			Mode:      provider.UpdateDelta,
		})
	}
	c.AddReasoning(provider.TextSegmentUpdate{
		ItemID:    "r-1",
		SegmentID: "s-1",
		Text:      "Нямам достъп до worktree-а, затова ще проверя архитектурата.",
		Mode:      provider.UpdateSnapshot,
	})

	// Tool call breaks reasoning sequence.
	c.AddToolStarted(provider.ToolStartedEvent{
		ToolCallID: "tc-1",
		ToolName:   "Read",
		Arguments:  provider.BoundedText{Text: `{"file_path":"README.md"}`},
	})
	c.AddToolCompleted(provider.ToolCompletedEvent{
		ToolCallID: "tc-1",
		Outcome:    provider.ToolSucceeded,
		Output:     provider.BoundedText{Text: "# Conduit"},
	})

	// Second reasoning block without IDs followed by snapshot.
	c.AddReasoning(provider.TextSegmentUpdate{Text: "Now ", Mode: provider.UpdateDelta})
	c.AddReasoning(provider.TextSegmentUpdate{Text: "done.", Mode: provider.UpdateDelta})
	c.AddReasoning(provider.TextSegmentUpdate{Text: "Now done.", Mode: provider.UpdateSnapshot})

	entries := c.Entries()
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries (reasoning, tool, reasoning), got %d: %+v", len(entries), entries)
	}
	if entries[0].Kind != "reasoning" || entries[0].Detail != "Нямам достъп до worktree-а, затова ще проверя архитектурата." {
		t.Fatalf("unexpected first reasoning entry: %+v", entries[0])
	}
	if entries[1].Label != "Read" || entries[1].Status != "succeeded" {
		t.Fatalf("unexpected tool entry: %+v", entries[1])
	}
	if entries[2].Kind != "reasoning" || entries[2].Detail != "Now done." {
		t.Fatalf("unexpected second reasoning entry: %+v", entries[2])
	}
}

func TestTurnIsReadOnly(t *testing.T) {
	cases := []struct {
		name               string
		role               domainmcp.Role
		scope              domainmcp.ScopeKind
		writable, textOnly bool
		want               bool
	}{
		{"coder in a project", domainmcp.RoleCoder, domainmcp.ScopeProjectThread, true, false, false},
		{"reviewer in a project", domainmcp.RoleReviewer, domainmcp.ScopeProjectThread, true, false, true},
		{"coder in its own chat", domainmcp.RoleCoder, domainmcp.ScopeGlobalHome, true, false, false},
		{"assistant that may write, in its own chat", domainmcp.RoleAssistant, domainmcp.ScopeGlobalHome, true, false, false},
		{"bot set to read-only, in its own chat", domainmcp.RoleCoder, domainmcp.ScopeGlobalHome, false, false, true},
		{"suggestion", domainmcp.RoleCoder, domainmcp.ScopeGlobalHome, true, true, true},
	}
	for _, tc := range cases {
		request := BotTurnRequest{Bot: bots.EffectiveBotProfile{Role: tc.role, WorkspaceWritable: tc.writable}, ScopeKind: tc.scope, ReadOnly: tc.textOnly}
		if got := turnIsReadOnly(request); got != tc.want {
			t.Errorf("%s: read-only = %t", tc.name, got)
		}
	}
}

package chat

import (
	"testing"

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

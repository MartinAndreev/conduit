package claude

import (
	"encoding/json"
	"testing"
)

func TestParseContextUsageResponse(t *testing.T) {
	raw := json.RawMessage(`{
		"model": "claude-opus-5-6",
		"totalTokens": 275900,
		"rawMaxTokens": 400000,
		"maxTokens": 367000,
		"percentage": 69,
		"isAutoCompactEnabled": true,
		"autoCompactThreshold": 367000,
		"categories": [
			{"id": "messages", "name": "Messages", "tokens": 248800, "isDeferred": false},
			{"id": "free_space", "name": "Free space", "tokens": 91200, "isDeferred": false},
			{"id": "autocompact_buffer", "name": "Autocompact buffer", "tokens": 33000, "isDeferred": false},
			{"id": "mcp_instructions", "name": "MCP instructions", "tokens": 1600, "isDeferred": false},
			{"id": "mcp_tools", "name": "MCP tools (deferred)", "tokens": 37100, "isDeferred": true},
			{"id": "system_tools_deferred", "name": "System tools (deferred)", "tokens": 21800, "isDeferred": true}
		]
	}`)

	rep, ok := parseContextUsageResponse(raw)
	if !ok {
		t.Fatalf("expected parseContextUsageResponse to succeed")
	}
	if rep.Model != "claude-opus-5-6" || rep.UsedTokens != 275900 || rep.WindowTokens != 400000 || rep.Percentage != 69 {
		t.Fatalf("unexpected report header: %+v", rep)
	}
	if !rep.AutoCompactEnabled || rep.AutoCompactAtTokens != 367000 {
		t.Fatalf("unexpected autocompact fields: %+v", rep)
	}
	if len(rep.Categories) != 6 {
		t.Fatalf("expected 6 categories, got %d", len(rep.Categories))
	}
	if !rep.Categories[4].Deferred || rep.Categories[4].Tokens != 37100 {
		t.Fatalf("expected deferred MCP tools category, got %+v", rep.Categories[4])
	}
}

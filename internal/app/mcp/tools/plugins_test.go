package tools

import (
	"encoding/json"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestApprovalSummaryNamesTheConnection(t *testing.T) {
	entry := pluginToolEntry(Ports{}, plugins.AgentTool{
		Name: "plugin__db__change", PluginID: "acme.db", PluginName: "Database", Tool: "change",
		Access: plugins.AccessWrite, Connections: map[string]string{"a1b2": "Production"},
	})
	for args, want := range map[string]string{
		`{"connection":"a1b2","sql":"DELETE"}`: `Plugin "Database" (acme.db): run "change" on "Production", which can change data`,
		`{"connection":"other"}`:               `Plugin "Database" (acme.db): run "change", which can change data`,
	} {
		if got := entry.ApprovalSummary(json.RawMessage(args)); got != want {
			t.Errorf("%s: %s", args, got)
		}
	}
}

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	appvisuals "github.com/MartinAndreev/conduit/internal/app/visuals"
	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
)

func TestRenderVisualTool(t *testing.T) {
	svc := appvisuals.NewService(appvisuals.Config{DataDir: t.TempDir()})
	reg := NewRegistry(Ports{Visuals: svc})

	entry, ok := reg.Lookup(mcp.ToolRenderVisual)
	if !ok {
		t.Fatalf("expected %s to be registered", mcp.ToolRenderVisual)
	}
	if !entry.PortAvailable(reg.Ports()) {
		t.Fatal("expected PortAvailable to be true when Visuals port is wired")
	}

	// Verify every bot role receives CapVisualRender in its policy.
	for _, role := range rules.Roles() {
		pol, exists := rules.RolePolicy(role)
		if !exists {
			t.Fatalf("missing policy for role %s", role)
		}
		found := false
		for _, capName := range pol.Allowed {
			if capName == rules.CapVisualRender {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("role %s is missing CapVisualRender", role)
		}
	}

	lease := mcp.SessionLease{
		ID: "lease-1",
		SessionIdentity: mcp.SessionIdentity{
			BotID:     "architect",
			Role:      mcp.RoleArchitect,
			ScopeKind: mcp.ScopeProjectThread,
			ProjectID: "proj-1",
			ThreadID:  "thr-1",
		},
	}

	rawArgs := json.RawMessage(`{"title":"Architecture Diagram","kind":"diagram","html":"<svg viewBox='0 0 100 40'><text x='10' y='25'>OK</text></svg>"}`)
	res, err := entry.Execute(context.Background(), reg.Ports(), lease, rawArgs)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	m, ok := res.(map[string]any)
	if !ok {
		t.Fatalf("expected map result, got %T", res)
	}
	directive, _ := m["directive"].(string)
	if !strings.HasPrefix(directive, `::conduit-visual{id="vis_`) || !strings.Contains(directive, `title="Architecture Diagram"`) {
		t.Fatalf("unexpected directive: %q", directive)
	}
	visID, _ := m["visual_id"].(string)
	stored, err := svc.Get(context.Background(), visID)
	if err != nil {
		t.Fatalf("stored visual lookup failed: %v", err)
	}
	if stored.BotID != "architect" || stored.ProjectID != "proj-1" {
		t.Fatalf("unexpected stored metadata: %+v", stored)
	}
}

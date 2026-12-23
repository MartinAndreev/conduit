package tools

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
)

func TestBrowserToolsAllowedInGlobalHomeForReviewer(t *testing.T) {
	revPolicy, ok := rules.RolePolicy(rules.RoleReviewer)
	if !ok {
		t.Fatal("missing reviewer policy")
	}
	hasRead := false
	hasControl := false
	for _, cap := range revPolicy.Allowed {
		if cap == rules.CapBrowserRead {
			hasRead = true
		}
		if cap == rules.CapBrowserControl {
			hasControl = true
		}
	}
	if !hasRead || !hasControl {
		t.Fatalf("expected reviewer to have browser.read + browser.control, got %+v", revPolicy.Allowed)
	}

	for _, entry := range browserTools() {
		if entry.Spec.Scope != mcp.ToolScopeBotSelf {
			t.Fatalf("browser tool %s expected scope %q, got %q", entry.Spec.Name, mcp.ToolScopeBotSelf, entry.Spec.Scope)
		}
	}

	if got := browserProjectID(mcp.SessionLease{}); got != "__global__" {
		t.Fatalf("expected __global__ fallback for global_home lease, got %q", got)
	}
	if got := browserProjectID(mcp.SessionLease{SessionIdentity: mcp.SessionIdentity{ProjectID: "proj-1"}}); got != "proj-1" {
		t.Fatalf("expected proj-1 for project lease, got %q", got)
	}
}

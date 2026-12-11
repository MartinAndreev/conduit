package claude

import (
	"slices"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestLaunchArgumentsWithMCPPreApprovesAndHidesSecretsFromArgv(t *testing.T) {
	secret := "super-secret-mcp-token-xyz"
	srv := provider.MCPServerConfig{
		Name:           "conduit",
		Command:        "/usr/local/bin/conduit",
		Args:           []string{"mcp-bridge", "--socket", "/tmp/cnd-501-abcd/1-aa/s1/s.sock", "--owner-pid", "1234", "--token-env", "CONDUIT_MCP_TOKEN"},
		Env:            map[string]string{"CONDUIT_MCP_TOKEN": secret},
		RuntimeRoot:    "/tmp/cnd-501-abcd",
		SessionDir:     "/tmp/cnd-501-abcd/1-aa/s1",
		ConfigFilePath: "/tmp/cnd-501-abcd/1-aa/s1/mcp.json",
	}

	args := launchArgumentsWithMCP("sess-uuid", "claude-sonnet-4-6", nil, []provider.MCPServerConfig{srv})
	joined := strings.Join(args, " ")

	if strings.Contains(joined, secret) {
		t.Fatalf("secret token leaked into Claude CLI argv: %s", joined)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Fatal("missing --strict-mcp-config")
	}
	if !slices.Contains(args, "--mcp-config") || !slices.Contains(args, srv.ConfigFilePath) {
		t.Fatalf("missing --mcp-config %s in %v", srv.ConfigFilePath, args)
	}
	if !slices.Contains(args, "--allowedTools") || !slices.Contains(args, "mcp__conduit__*") {
		t.Fatalf("missing MCP tool pre-approval --allowedTools mcp__conduit__* in %v", args)
	}
	if !strings.Contains(joined, srv.RuntimeRoot) {
		t.Fatalf("expected runtime root deny rule in --settings: %s", joined)
	}
	if !strings.Contains(joined, `"allowRead":["`+srv.SessionDir+`"]`) {
		t.Fatalf("expected session dir allowRead exception in --settings: %s", joined)
	}

	if launchConfigHashFor(false) != launchConfigHash() {
		t.Fatal("zero-MCP launchConfigHash changed")
	}
	if launchConfigHashFor(true) == launchConfigHashFor(false) {
		t.Fatal("MCP-enabled launchConfigHash must differ from legacy hash so ProtectedPaths stays honestly unverified")
	}
}

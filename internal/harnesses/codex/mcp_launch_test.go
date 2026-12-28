package codex

import (
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestLaunchArgumentsWithMCPUsesEnvVarsNotArgvAndIsolatesRuntimeRoot(t *testing.T) {
	secret := "codex-ephemeral-secret-999"
	srv := provider.MCPServerConfig{
		Name:        "conduit",
		Command:     "/usr/local/bin/conduit",
		Args:        []string{"mcp-bridge", "--socket", "/tmp/cnd-501-abcd/1-aa/s1/s.sock", "--owner-pid", "42", "--token-env", "CONDUIT_MCP_TOKEN"},
		Env:         map[string]string{"CONDUIT_MCP_TOKEN": secret},
		RuntimeRoot: "/tmp/cnd-501-abcd",
		SessionDir:  "/tmp/cnd-501-abcd/1-aa/s1",
	}

	args := launchArgumentsWithMCP(projectRootsWrite, []provider.MCPServerConfig{srv})
	joined := strings.Join(args, " ")

	if strings.Contains(joined, secret) {
		t.Fatalf("secret token leaked into Codex CLI argv: %s", joined)
	}
	if !strings.Contains(joined, `mcp_servers.conduit.command="/usr/local/bin/conduit"`) {
		t.Fatalf("missing mcp_servers.conduit.command in %s", joined)
	}
	if !strings.Contains(joined, `mcp_servers.conduit.env_vars=["CONDUIT_MCP_TOKEN"]`) {
		t.Fatalf("missing mcp_servers.conduit.env_vars in %s", joined)
	}
	if !strings.Contains(joined, `mcp_servers.conduit.default_tools_approval_mode="approve"`) {
		t.Fatalf("Codex would refuse Conduit's own tools: %s", joined)
	}
	if !strings.Contains(joined, `"/tmp/cnd-501-abcd"="none"`) || !strings.Contains(joined, `"/tmp/cnd-501-abcd/1-aa/s1"="write"`) {
		t.Fatalf("expected runtime root deny and session dir allow in sandbox profile: %s", joined)
	}

	env := launchMCPEnv([]provider.MCPServerConfig{srv})
	if len(env) != 1 || env[0] != "CONDUIT_MCP_TOKEN="+secret {
		t.Fatalf("unexpected MCP child env: %v", env)
	}
	if launchConfigHashFor(projectRootsWrite, false) != launchConfigHash(projectRootsWrite) {
		t.Fatal("zero-MCP launchConfigHash changed")
	}
	if launchConfigHashFor(projectRootsWrite, true) == launchConfigHashFor(projectRootsWrite, false) {
		t.Fatal("MCP-enabled launchConfigHash must differ from legacy hash")
	}
}

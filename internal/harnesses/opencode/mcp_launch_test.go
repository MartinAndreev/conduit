package opencode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/harnesses/opencode/rules"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestPlanServerLaunchWithMCPAndSecretRedaction(t *testing.T) {
	secret := "opencode-mcp-secret-token-777"
	srv := provider.MCPServerConfig{
		Name:        "conduit",
		Command:     "/usr/local/bin/conduit",
		Args:        []string{"mcp-bridge", "--socket", "/tmp/cnd-501-abcd/1-aa/s1/s.sock", "--owner-pid", "99", "--token-env", "CONDUIT_MCP_TOKEN"},
		Env:         map[string]string{"CONDUIT_MCP_TOKEN": secret},
		RuntimeRoot: "/tmp/cnd-501-abcd",
		SessionDir:  "/tmp/cnd-501-abcd/1-aa/s1",
	}

	facts := rules.SandboxFacts{
		Darwin:           true,
		SandboxExecFound: true,
		HomeResolved:     true,
		ProtectedPath:    "/Users/test/.conduit",
	}
	legacy := planServerLaunch("opencode", "/work", "srv-pass", facts)
	withMCP, err := planServerLaunchWithMCP("opencode", "/work", "srv-pass", facts, []provider.MCPServerConfig{srv}, nil)
	if err != nil {
		t.Fatalf("planServerLaunchWithMCP failed: %v", err)
	}

	// Hostile/unquotable Seatbelt path must fail closed instead of dropping deny rule.
	badSrv := srv
	badSrv.RuntimeRoot = `/tmp/bad\path`
	if _, err := planServerLaunchWithMCP("opencode", "/work", "srv-pass", facts, []provider.MCPServerConfig{badSrv}, nil); err == nil {
		t.Fatal("expected fail-closed error when RuntimeRoot contains backslash")
	}

	if withMCP.configHash == legacy.configHash {
		t.Fatal("MCP-enabled OpenCode launch hash must differ from legacy hash")
	}
	joinedArgs := strings.Join(withMCP.spec.Args, " ")
	if strings.Contains(joinedArgs, secret) {
		t.Fatalf("MCP token leaked into OpenCode argv: %s", joinedArgs)
	}
	if !strings.Contains(joinedArgs, `(deny file-read* file-write* (subpath "/tmp/cnd-501-abcd"))`) {
		t.Fatalf("missing Seatbelt deny for runtime root: %s", joinedArgs)
	}
	if !strings.Contains(joinedArgs, `(allow file-read* file-write* (subpath "/tmp/cnd-501-abcd/1-aa/s1"))`) {
		t.Fatalf("missing Seatbelt allow for session dir: %s", joinedArgs)
	}

	foundCfg := false
	for _, entry := range withMCP.spec.Env {
		if strings.HasPrefix(entry, "OPENCODE_CONFIG_CONTENT=") {
			foundCfg = true
			if !strings.Contains(entry, `"conduit"`) || !strings.Contains(entry, secret) {
				t.Fatalf("unexpected OPENCODE_CONFIG_CONTENT: %s", entry)
			}
		}
	}
	if !foundCfg {
		t.Fatalf("missing OPENCODE_CONFIG_CONTENT in env: %v", withMCP.spec.Env)
	}

	// Verify extended redactor masks BOTH server password and MCP token.
	secrets := extractMCPSecrets([]provider.MCPServerConfig{srv})
	sess := &session{
		endpoint:     newServerEndpoint("http://127.0.0.1:9999", "srv-pass"),
		extraSecrets: func() []string { return secrets },
	}
	ev := &nativeEvent{Type: "tool"}
	ev.Part.State.Output = "env dumped srv-pass and " + secret
	ev.Part.State.Input = json.RawMessage(`{"tok":"` + secret + `"}`)
	sess.redactEvent(ev)
	if strings.Contains(ev.Part.State.Output, secret) || strings.Contains(ev.Part.State.Output, "srv-pass") {
		t.Fatalf("redactEvent failed to mask secrets in Output: %s", ev.Part.State.Output)
	}
	if strings.Contains(string(ev.Part.State.Input), secret) {
		t.Fatalf("redactEvent failed to mask MCP token in JSON Input: %s", string(ev.Part.State.Input))
	}
}

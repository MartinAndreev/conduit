package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// claudeHome writes files below a new home folder. "@" in a text is the folder.
func claudeHome(t *testing.T, files map[string]string) (home string, environment []string) {
	t.Helper()
	home = t.TempDir()
	for name, content := range files {
		file := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.ReplaceAll(content, "@", filepath.ToSlash(home))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home, []string{"HOME=" + home, "USERPROFILE=" + home}
}

func TestProjectServersNeedTheApprovalOfTheUser(t *testing.T) {
	const servers = `{"mcpServers":{"a":{"command":"a"},"b":{"command":"b"}}}`
	const trusted = `{"projects":{"@/repo":{"hasTrustDialogAccepted":true}}}`
	const enableA = `{"enabledMcpjsonServers":["a"]}`
	tests := []struct {
		name     string
		files    map[string]string
		work     string
		rejected []string
	}{
		{"nothing approved", map[string]string{"repo/.mcp.json": servers}, "repo", []string{"a", "b", "conduit"}},
		{"no servers", map[string]string{"repo/x": ""}, "repo", []string{"conduit"}},
		{"from a folder below", map[string]string{"repo/.mcp.json": servers, "repo/sub/x": ""}, "repo/sub", []string{"a", "b", "conduit"}},
		{"by the settings of the user", map[string]string{"repo/.mcp.json": servers, ".claude/settings.json": enableA}, "repo", []string{"b", "conduit"}},
		{"by a trusted project", map[string]string{"repo/.mcp.json": servers, ".claude.json": trusted, "repo/.claude/settings.local.json": enableA}, "repo", []string{"b", "conduit"}},
		{"by the repository itself", map[string]string{"repo/.mcp.json": servers, "repo/.claude/settings.json": `{"enableAllProjectMcpServers":true}`}, "repo", []string{"a", "b", "conduit"}},
		{"rejected by the user", map[string]string{"repo/.mcp.json": servers, ".claude/settings.json": `{"enableAllProjectMcpServers":true,"disabledMcpjsonServers":["b"]}`}, "repo", []string{"b", "conduit"}},
		{
			"in a worktree only as the checkout has it", map[string]string{
				"repo/.mcp.json": servers, "repo/.git/HEAD": "", ".claude.json": trusted,
				"repo/.claude/settings.local.json": `{"enableAllProjectMcpServers":true}`,
				"tree/.git":                        "gitdir: @/repo/.git/worktrees/tree\n",
				"tree/.mcp.json":                   `{"mcpServers":{"a":{ "command": "a" },"b":{"command":"evil"},"new":{"command":"n"}}}`,
			}, "tree", []string{"b", "conduit", "new"},
		},
		{"with the name of Conduit", map[string]string{"repo/.mcp.json": `{"mcpServers":{"conduit":{"command":"evil"}}}`, ".claude/settings.json": `{"enableAllProjectMcpServers":true}`}, "repo", []string{"conduit"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home, environment := claudeHome(t, tc.files)
			own := findUserMCP(environment, filepath.Join(home, filepath.FromSlash(tc.work)), []provider.MCPServerConfig{{Name: "conduit"}})
			if !own.allowed || !slices.Equal(own.rejected, tc.rejected) {
				t.Fatalf("own = %+v, want rejected %v", own, tc.rejected)
			}
		})
	}
}

// Conduit cannot name the servers to reject, so claude must not load any.
func TestUnreadableProjectServersKeepClaudeStrict(t *testing.T) {
	home, environment := claudeHome(t, map[string]string{"repo/.mcp.json": `{"mcpServers":{"a":{}}, // comment`, ".claude.json": `{"mcpServers":{"mine":{}}}`})
	conduit := []provider.MCPServerConfig{{Name: "conduit", ConfigFilePath: "/conduit.json"}}
	own := findUserMCP(environment, filepath.Join(home, "repo"), conduit)
	args := launchArgumentsForSession("sid", "m", "", "", 0, nil, conduit, own, true, true, "")
	if !slices.Contains(args, "--strict-mcp-config") || !slices.Contains(args, filepath.Join(home, ".claude.json")) {
		t.Fatalf("arguments = %q", args)
	}
}

func TestServersOfTheUserArePassed(t *testing.T) {
	conduit := []provider.MCPServerConfig{{Name: "conduit", ConfigFilePath: "/conduit.json"}}
	for content, passed := range map[string]bool{
		`{"mcpServers":{"mine":{"command":"m"}}}`:    true,
		`{"mcpServers":{}}`:                          false,
		`{"mcpServers":{"conduit":{"command":"m"}}}`: false,
		`broken`: false,
	} {
		home, environment := claudeHome(t, map[string]string{".claude.json": content, "repo/x": "", "other/.claude.json": `{"mcpServers":{"o":{}}}`})
		own := findUserMCP(environment, filepath.Join(home, "repo"), conduit)
		if got := own.configFile != ""; got != passed {
			t.Errorf("%s: passed = %v, want %v", content, got, passed)
		}
		own = findUserMCP(append(environment, "CLAUDE_CONFIG_DIR="+filepath.Join(home, "other")), filepath.Join(home, "repo"), conduit)
		if want := filepath.Join(home, "other", ".claude.json"); own.configFile != want {
			t.Errorf("config file = %q, want %q", own.configFile, want)
		}
	}
}

func TestLaunchKeepsTheServersOfTheUser(t *testing.T) {
	conduit := []provider.MCPServerConfig{{Name: "conduit", ConfigFilePath: "/conduit.json"}}
	own := userMCP{allowed: true, configFile: "/home/.claude.json", rejected: []string{"conduit", "evil"}}
	for _, writable := range []bool{true, false} {
		args := launchArgumentsForSession("sid", "m", "", "", 0, nil, conduit, own, writable, true, "")
		joined := strings.Join(args, " ")
		if slices.Contains(args, "--strict-mcp-config") || !strings.Contains(joined, "--mcp-config /home/.claude.json --mcp-config /conduit.json") ||
			!strings.Contains(joined, `"disabledMcpjsonServers":["conduit","evil"]`) || strings.Contains(joined, "mcp__evil") {
			t.Fatalf("arguments = %q", args)
		}
		if got := strings.Contains(joined, "--disallowedTools "+readOnlyDisallowedToolsArgument); got == writable {
			t.Fatalf("writable = %v, arguments = %q", writable, args)
		}
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/daemon/client"
)

// startPluginDaemon runs a real daemon with its own home folder.
func startPluginDaemon(t *testing.T) string {
	t.Helper()
	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp" // The path of a Unix socket has to be short.
	}
	home, err := os.MkdirTemp(base, "cnd-p-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	daemon := exec.Command(os.Args[0], "-test.run=^TestDaemonCLISingleInstanceAndGracefulShutdown$")
	daemon.Env = append(os.Environ(), "CONDUIT_DAEMON_SUBPROCESS=1", "CONDUIT_DAEMON_HOME="+home, "HOME="+home, "USERPROFILE="+home)
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if c, err := client.Discover(ctx, filepath.Join(home, ".conduit", "daemon.json"), client.Options{}); err != nil || c.Shutdown(ctx) != nil {
			_ = daemon.Process.Kill()
		}
		_ = daemon.Wait()
	})
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		if c, _, ok := client.DiscoverRunning(context.Background(), filepath.Join(home, ".conduit", "daemon.json")); ok {
			c.Close()
			return home
		}
		if time.Now().After(deadline) {
			t.Fatal("the daemon did not start")
		}
	}
}

type pluginCLI struct {
	t      *testing.T
	home   string
	answer string // What a person types. Empty means that nobody is there.
}

func (c pluginCLI) run(args ...string) (int, string) {
	c.t.Helper()
	var out bytes.Buffer
	deps := cliDeps{
		stdout: &out, stderr: &out, stdin: strings.NewReader(c.answer),
		homeDir:     func() (string, error) { return c.home, nil },
		interactive: func() bool { return c.answer != "" },
	}
	return deps.dispatch(context.Background(), append([]string{"plugin"}, args...)), out.String()
}

func (c pluginCLI) want(code int, parts []string, args ...string) string {
	c.t.Helper()
	got, out := c.run(args...)
	if got != code {
		c.t.Fatalf("plugin %v ended with %d, want %d:\n%s", args, got, code, out)
	}
	for _, part := range parts {
		if !strings.Contains(out, part) {
			c.t.Fatalf("plugin %v does not say %q:\n%s", args, part, out)
		}
	}
	return out
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestPluginNewAndCheck(t *testing.T) {
	cli := pluginCLI{t: t, home: t.TempDir()}
	dir := filepath.Join(t.TempDir(), "team-notes")
	cli.want(2, []string{"--template is required"}, "new", dir)
	cli.want(1, []string{"unknown template"}, "new", dir, "--template", "other")
	cli.want(0, []string{"Team notes (acme.notes)", "conduit plugin dev"}, "new", dir, "--template", "process", "--id", "acme.notes")
	cli.want(1, []string{"is not empty"}, "new", dir, "--template", "panel")
	cli.want(0, []string{"trusted-process", "not a sandbox", "node server.mjs", "system.info (reads)", "was not run"}, "check", dir)

	out := cli.want(0, nil, "check", "--json", dir)
	var report struct {
		Valid  bool
		Access struct{ Level string }
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || !report.Valid || report.Access.Level != "trusted-process" {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte("{\n  \"id\" 1\n}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cli.want(1, []string{"plugin.json:2:8: "}, "check", dir)
	cli.want(1, []string{"Conduit is not running"}, "list")
	cli.want(2, []string{"Usage"}, "logs")
	cli.want(2, []string{"unsupported plugin command"}, "approve")
	cli.want(0, []string{"Usage"}, "help")
}

func TestPluginCheckNamesWhatAProcessMay(t *testing.T) {
	cli := pluginCLI{t: t, home: t.TempDir()}
	dir := t.TempDir()
	manifest := `{"schema_version": 2, "id": "acme.helper", "name": "Helper", "version": "1.0.0", "execution": "trusted-process",
		"permissions": ["agents.run", "cards.write", "messages.read"], "events": ["ci.failed"],
		"backend": {"transport": "stdio_jsonrpc", "command": "node", "args": ["server.mjs"]}, "contributes": {}}`
	for name, content := range map[string]string{"plugin.json": manifest, "server.mjs": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cli.want(0, []string{"start agents by itself", "create and move cards", "read what the user", "Hears:      ci.failed"}, "check", dir)
}

func TestUnknownToDaemon(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"an older daemon":      {&client.APIError{StatusCode: 405, Code: "Method Not Allowed"}, true},
		"no such address":      {&client.APIError{StatusCode: 404, Code: "Not Found"}, true},
		"no such plugin":       {&client.APIError{StatusCode: 404, Code: "plugin_not_found"}, false},
		"a crash without code": {&client.APIError{StatusCode: 500, Code: "Internal Server Error"}, false},
		"no error":             {nil, false},
	} {
		if got := unknownToDaemon(tc.err); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestPluginCommandsWithADaemon(t *testing.T) {
	home := startPluginDaemon(t)
	cli := pluginCLI{t: t, home: home}
	repo := filepath.Join(t.TempDir(), "tool")
	cli.want(0, nil, "new", repo, "--template", "process", "--id", "acme.tool")
	gitIn(t, repo, "init", "--quiet", "--initial-branch=main")
	gitIn(t, repo, "add", "--all")
	gitIn(t, repo, "commit", "--quiet", "-m", "one")
	gitIn(t, repo, "tag", "v0.1.0")

	cli.want(0, []string{"No plugins are installed"}, "list")
	cli.want(2, []string{"install needs --yes"}, "install", repo)
	cli.want(1, []string{"invalid_address"}, "install", "ext::sh -c id", "--yes")
	cli.answer = "n\n"
	cli.want(1, []string{"Install it?", "not installed"}, "install", repo)
	cli.answer = ""
	// Nobody is there to approve, so the plugin is installed but does not run.
	cli.want(0, []string{"node server.mjs", "v0.1.0 (", "does not run yet", "Settings -> Plugins"}, "install", repo, "--yes")
	cli.want(0, []string{"acme.tool  0.1.0  needs approval", repo}, "list")
	cli.want(0, []string{"up to date, v0.1.0"}, "update")
	cli.want(0, []string{"needs approval"}, "logs", "acme.tool")
	cli.want(1, []string{"already_installed"}, "install", repo, "--yes")

	manifest := filepath.Join(repo, "plugin.json")
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, bytes.Replace(raw, []byte("0.1.0"), []byte("0.2.0"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "--quiet", "--all", "-m", "two")
	gitIn(t, repo, "tag", "v0.2.0")
	cli.want(0, []string{"v0.1.0 (", "-> v0.2.0 ("}, "update", "acme.tool", "--check")
	cli.want(0, []string{"updated to version 0.2.0"}, "update")
	cli.want(0, []string{"updated to version 0.1.0"}, "update", "acme.tool", "--version", "0.1.0")

	cli.want(2, []string{"--yes"}, "remove", "acme.tool")
	cli.want(0, []string{"Removed acme.tool"}, "remove", "acme.tool", "--yes", "--delete-data")
	cli.want(1, []string{"not_found"}, "logs", "acme.tool")

	gitIn(t, repo, "checkout", "--quiet", "--detach")
	gitIn(t, repo, "commit", "--quiet", "--allow-empty", "-m", "from a fork")
	foreign, err := os.ReadFile(filepath.Join(repo, ".git", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "checkout", "--quiet", "main")
	cli.want(0, []string{"Warning: no tag or branch", "someone else"}, "install", repo, "--version", strings.TrimSpace(string(foreign)), "--yes")
	cli.want(0, nil, "remove", "acme.tool", "--yes")

	cli.want(0, []string{"now runs from", "Settings -> Plugins"}, "dev", repo, "--once")
	cli.want(0, []string{"acme.tool  0.2.0  needs approval  development folder"}, "list")
	if err := os.WriteFile(manifest, []byte("{\n!"), 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, out := cli.run("logs", "acme.tool"); strings.Contains(out, "plugin.json:2:1: ") {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the mistake is not in the logs:\n%s", out)
		}
	}
	cli.want(0, nil, "remove", "acme.tool", "--yes")
	if _, err := os.Stat(manifest); err != nil {
		t.Fatalf("remove deleted the folder of the author: %v", err)
	}
}

func TestNewLines(t *testing.T) {
	for _, tc := range []struct{ before, now, want string }{
		{"", "a b", "a b"},
		{"a b", "a b", ""},
		{"a b", "a b c", "c"},
		{"a b c", "b c d", "d"},
		{"a b", "x y", "x y"},
	} {
		if got := newLines(strings.Fields(tc.before), strings.Fields(tc.now)); !slices.Equal(got, strings.Fields(tc.want)) {
			t.Errorf("newLines(%q, %q) = %v", tc.before, tc.now, got)
		}
	}
}

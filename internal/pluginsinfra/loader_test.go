package pluginsinfra

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const languageManifest = `{"schema_version":2,"id":"acme.zig","name":"Zig","version":"1.0.0","execution":"data",
	"contributes":{"languages":[{"id":"zig","name":"Zig","extensions":[".zig"],"grammar":"zig.json","scope_name":"source.zig"}]}}`

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("no right to create links")
		}
		t.Fatal(err)
	}
}

func TestBuiltinManifestsAreValid(t *testing.T) {
	for _, plugin := range BuiltinManifests() {
		if err := rules.ValidateManifest(plugin.Manifest); err != nil {
			t.Errorf("%s: %v", plugin.Manifest.ID, err)
		}
	}
}

func TestFolderHash(t *testing.T) {
	read := func(dir string) string {
		t.Helper()
		content, err := readFolder(context.Background(), dir, defaultFolderLimits)
		if err != nil {
			t.Fatal(err)
		}
		return content.hash
	}
	files := map[string]string{"plugin.json": "{}", "a/b.js": "1", "a.js": "2"}
	first, second := t.TempDir(), t.TempDir()
	writeFiles(t, first, files)
	writeFiles(t, second, files)
	base := read(first)
	if base != read(second) {
		t.Fatal("the same files give different hashes")
	}
	writeFiles(t, first, map[string]string{".git/HEAD": "x", ".DS_Store": "x", "a/.DS_Store": "x"})
	if read(first) != base {
		t.Fatal(".git or .DS_Store changed the hash")
	}

	for name, change := range map[string]map[string]string{
		"content":         {"a.js": "3"},
		"new file":        {"c.js": ""},
		"hidden file":     {".env": "x"},
		"nested .git":     {"a/.git/config": "x"},
		"content in path": {"a/b.js1": ""},
	} {
		dir := t.TempDir()
		writeFiles(t, dir, files)
		writeFiles(t, dir, change)
		if read(dir) == base {
			t.Errorf("%s did not change the hash", name)
		}
	}
	if err := os.Rename(filepath.Join(second, "a.js"), filepath.Join(second, "z.js")); err != nil {
		t.Fatal(err)
	}
	if read(second) == base {
		t.Error("a new name did not change the hash")
	}
}

func TestFolderLimitsAndLinks(t *testing.T) {
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"secret": "x"})
	limits := folderLimits{entries: 5, bytes: 100}
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, dir string)
		want    string
	}{
		"link inside":       {func(t *testing.T, dir string) { link(t, "a.js", filepath.Join(dir, "l")) }, ""},
		"link out":          {func(t *testing.T, dir string) { link(t, "../secret", filepath.Join(dir, "l")) }, "leaves"},
		"absolute link":     {func(t *testing.T, dir string) { link(t, filepath.Join(outside, "secret"), filepath.Join(dir, "l")) }, "leaves"},
		"link to a folder":  {func(t *testing.T, dir string) { link(t, outside, filepath.Join(dir, "l")) }, "leaves"},
		"link into .git":    {func(t *testing.T, dir string) { link(t, ".git/hook", filepath.Join(dir, "l")) }, "leaves"},
		"link to nothing":   {func(t *testing.T, dir string) { link(t, "missing", filepath.Join(dir, "l")) }, "no target"},
		"link for manifest": {func(t *testing.T, dir string) { swapManifestForLink(t, dir) }, "regular file"},
		"too many files": {func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{"1": "", "2": "", "3": "", "4": ""})
		}, "more than 5"},
		"too many bytes": {func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"1": strings.Repeat("a", 101)}) }, "over 100 bytes"},
		"manifest too large": {func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{"plugin.json": strings.Repeat(" ", maxManifestBytes+1)})
		}, "plugin.json is over"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"plugin.json": "{}", "a.js": "2", ".git/hook": "x"})
			tc.prepare(t, dir)
			_, err := readFolder(context.Background(), dir, limits)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func swapManifestForLink(t *testing.T, dir string) {
	if err := os.Rename(filepath.Join(dir, "plugin.json"), filepath.Join(dir, "real.json")); err != nil {
		t.Fatal(err)
	}
	link(t, "real.json", filepath.Join(dir, "plugin.json"))
}

func TestLoadPluginDirChecksFiles(t *testing.T) {
	load := func(files map[string]string) (DiscoveredPlugin, []string, error) {
		dir := t.TempDir()
		writeFiles(t, dir, files)
		return LoadPluginDir(context.Background(), dir, plugins.SourceUserDir)
	}
	plugin, warnings, err := load(map[string]string{"plugin.json": languageManifest, "zig.json": "{}"})
	if err != nil || len(warnings) != 0 || plugin.ContentHash == "" {
		t.Fatalf("plugin = %+v, warnings = %v, err = %v", plugin, warnings, err)
	}
	mcp := func(extra string) string {
		return `{"schema_version":2,"id":"acme.x","name":"X","version":"1.0.0","execution":"trusted-process",` + extra + `}`
	}
	for name, tc := range map[string]struct{ manifest, want string }{
		"missing grammar":  {languageManifest, "not a file in the plugin folder"},
		"missing command":  {mcp(`"backend":{"transport":"mcp_stdio","command":"./server"}`), "not a file in the plugin folder"},
		"v1 fields in v2":  {mcp(`"ui":{"slots":[]},"backend":{"transport":"mcp_stdio","command":"npx"}`), "use contributes"},
		"nothing in it":    {mcp(`"builtin":true`), "contributes nothing"},
		"claims built-in":  {mcp(`"builtin":true,"backend":{"transport":"builtin"}`), "part of Conduit"},
		"future schema":    {`{"schema_version":3}`, "schema_version 3"},
		"not json":         {`{`, "parse manifest"},
		"wrong field type": {mcp(`"backend":"npx"`), "parse manifest"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := load(map[string]string{"plugin.json": tc.manifest}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestVersion1ManifestIsNormalized(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"plugin.json": `{"id":"acme.old","name":"Old","version":"0.1.0",
		"backend":{"transport":"stdio_jsonrpc","command":"old-plugin","capabilities":["pm"]},
		"ui":{"slots":["kanban_card"],"sandboxed_panels":[{"id":"p"}]},
		"editor":{"lsp_profiles":[{"language_id":"rust","command":"rust-analyzer","extensions":["rs"]}],"codemirror_extensions":["x"]}}`})
	plugin, warnings, err := LoadPluginDir(context.Background(), dir, plugins.SourceUserDir)
	if err != nil {
		t.Fatal(err)
	}
	m := plugin.Manifest
	if m.SchemaVersion != 2 || m.Execution != plugins.LevelTrustedProcess || len(m.Contributes.Panels) != 0 {
		t.Fatalf("manifest = %+v", m)
	}
	if servers := m.Contributes.LanguageServers; len(servers) != 1 || servers[0].Command != "rust-analyzer" || servers[0].Extensions[0] != ".rs" {
		t.Fatalf("language servers = %+v", servers)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "ui.slots, ui.sandboxed_panels, editor.codemirror_extensions") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestProcessHostWithoutGuardDoesNotStart(t *testing.T) {
	host := NewProcessHost(plugins.Manifest{ID: "acme.x", Backend: &plugins.BackendLayerSpec{
		Transport: plugins.TransportStdioJSONRPC, Command: os.Args[0],
	}}, HostOptions{})
	if err := host.Start(context.Background()); err == nil {
		_ = host.Stop(context.Background())
		t.Fatal("a process started without a guard")
	}
}

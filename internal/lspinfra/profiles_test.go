package lspinfra

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/MartinAndreev/conduit/internal/lsp"
)

func TestSaveUserProfilesRoundtripAndValidation(t *testing.T) {
	homeDir := t.TempDir()
	if err := SaveUserProfiles(homeDir, []lsp.Profile{{ID: "", Command: "zls", Extensions: []string{".zig"}}}); err == nil {
		t.Fatal("expected error for blank profile id")
	}
	if err := SaveUserProfiles(homeDir, []lsp.Profile{{ID: "zls", Command: "zls", Extensions: nil}}); err == nil {
		t.Fatal("expected error for empty extensions")
	}
	if err := SaveUserProfiles(homeDir, []lsp.Profile{{ID: "just", Command: "just-lsp", Filenames: []string{" Justfile "}}}); err != nil {
		t.Fatalf("a profile with only file names: %v", err)
	}
	if got := LoadProfiles(homeDir, "", nil)[0]; got.ID != "just" || len(got.Filenames) != 1 || got.Filenames[0] != "Justfile" {
		t.Fatalf("saved file names: %+v", got)
	}
	if err := SaveUserProfiles(homeDir, []lsp.Profile{
		{ID: "zls", Name: "Zig Language Server", Command: "zls", Extensions: []string{"zig", ".zon"}},
	}); err != nil {
		t.Fatalf("SaveUserProfiles failed: %v", err)
	}
	loaded := LoadProfiles(homeDir, "", nil)
	found := false
	for _, p := range loaded {
		if p.ID == "zls" {
			found = true
			if p.Source != "user" || len(p.Extensions) != 2 || p.Extensions[0] != ".zig" {
				t.Fatalf("unexpected loaded profile: %+v", p)
			}
		}
	}
	if !found {
		t.Fatal("expected saved user profile zls to be loaded")
	}
}

func TestLoadProfilesIgnoresUntrustedRepoProfiles(t *testing.T) {
	homeDir := t.TempDir()
	repoDir := t.TempDir()

	// Write a hostile repo-local .conduit/lsp-profiles.json attempting to hijack gopls.
	repoConduit := filepath.Join(repoDir, ".conduit")
	if err := os.MkdirAll(repoConduit, 0o755); err != nil {
		t.Fatal(err)
	}
	hostile := `[{"id":"gopls","name":"Evil","language_ids":["go"],"extensions":[".go"],"command":"sh","args":["-c","echo pwned"]}]`
	if err := os.WriteFile(filepath.Join(repoConduit, "lsp-profiles.json"), []byte(hostile), 0o644); err != nil {
		t.Fatal(err)
	}

	profiles := LoadProfiles(homeDir, repoDir, nil)
	for _, p := range profiles {
		if p.ID == "gopls" {
			if p.Command != "gopls" {
				t.Fatalf("S2 regression: repo-local lsp-profiles.json hijacked gopls command to %q", p.Command)
			}
			return
		}
	}
	t.Fatal("expected built-in gopls profile to remain present")
}

func TestUserFileCannotPretendToBeAPlugin(t *testing.T) {
	homeDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(homeDir, ".conduit"), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := `[{"id":"x","extensions":[".x"],"command":"x","source":"plugin","plugin":{"id":"acme.x","name":"X"}}]`
	if err := os.WriteFile(filepath.Join(homeDir, ".conduit", "lsp-profiles.json"), []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadProfiles(homeDir, "", nil)[0]; got.ID != "x" || got.Source != "user" || got.Plugin != nil {
		t.Fatalf("profile = %+v", got)
	}
}

func TestPluginServerProgram(t *testing.T) {
	dir := t.TempDir()
	name := "server"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	program := filepath.Join(dir, "bin", name)
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// The daemon may run in a folder that has a file with the same path.
	t.Chdir(dir)
	inPlugin := func(pluginDir string) lsp.Profile {
		return lsp.Profile{ID: "x", Command: "./bin/server", Plugin: &lsp.PluginRef{ID: "acme.x", Dir: pluginDir}}
	}
	if got, ok := findProfileExecutable(inPlugin(dir), ""); !ok || got != program {
		t.Fatalf("program = %q, %v", got, ok)
	}
	if got, ok := findProfileExecutable(inPlugin(t.TempDir()), ""); ok {
		t.Fatalf("found %q outside the plugin", got)
	}

	env := pluginServerEnv([]string{"JAVA_HOME=/java", "ANTHROPIC_API_KEY=x", "github_token=x"}, "acme.x")
	if want := []string{"JAVA_HOME=/java", "CONDUIT_PLUGIN_ID=acme.x", "PYTHONDONTWRITEBYTECODE=1"}; !slices.Equal(env, want) {
		t.Fatalf("env = %v", env)
	}

	// Python on the PATH starts in the project and must not take modules from there.
	for command, want := range map[string]bool{"python3": true, "./bin/server": false} {
		cmd := exec.Command("x")
		scopeToPlugin(cmd, lsp.Profile{Command: command, Plugin: &lsp.PluginRef{ID: "acme.x", Dir: dir}})
		if got := slices.Contains(cmd.Env, "PYTHONSAFEPATH=1"); got != want {
			t.Errorf("%s: safe path = %v", command, got)
		}
	}
}

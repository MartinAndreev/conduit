package lspinfra

import (
	"os"
	"path/filepath"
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
	if err := SaveUserProfiles(homeDir, []lsp.Profile{
		{ID: "zls", Name: "Zig Language Server", Command: "zls", Extensions: []string{"zig", ".zon"}},
	}); err != nil {
		t.Fatalf("SaveUserProfiles failed: %v", err)
	}
	loaded := LoadProfiles(homeDir, "")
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

	profiles := LoadProfiles(homeDir, repoDir)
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

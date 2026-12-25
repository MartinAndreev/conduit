package lspinfra

import (
	"os"
	"path/filepath"
	"testing"
)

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

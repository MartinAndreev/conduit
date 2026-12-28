package botsinfra

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/configuration"
)

func TestRepoLoaderManifestFingerprintAndSymlinkRejection(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()

	loader := RepoLoader{}
	empty, err := loader.LoadRepoManifest(ctx, repo)
	if err != nil {
		t.Fatalf("empty repo load failed: %v", err)
	}
	if empty.Present {
		t.Fatal("expected Present=false when .conduit/ is absent")
	}

	// Create valid .conduit/bots/coder/{bot.yaml,SOUL.md} + skill + groups.
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(repo, ".conduit", rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("bots/coder/bot.yaml", "id: coder\nname: Repo Coder\nrole: coder\nrecommended_tier: reasoning\nauto_triggers:\n  - kind: pr_event\n    spec: opened\n    enabled: true\n")
	mustWrite("bots/coder/SOUL.md", "# Repo Coder\nAlways run go test -race.")
	mustWrite("groups.yaml", "groups:\n  - id: backend\n    name: Backend\n    members: [coder]\n")
	mustWrite("skills/repo-lint/SKILL.md", "---\nid: repo-lint\nname: Repo Lint\ndescription: Runs repo lint\n---\n\nRun golangci-lint.\n")

	m1, err := loader.LoadRepoManifest(ctx, repo)
	if err != nil {
		t.Fatalf("LoadRepoManifest failed: %v", err)
	}
	if !m1.Present || len(m1.Bots) != 1 || len(m1.Groups) != 1 || len(m1.Skills) != 1 {
		t.Fatalf("unexpected manifest: %+v", m1)
	}
	if m1.ManifestHash == "" {
		t.Fatal("expected non-empty manifest_hash")
	}

	// Changing SOUL.md must deterministically change manifest_hash.
	mustWrite("bots/coder/SOUL.md", "# Repo Coder\nUpdated instructions.")
	m2, err := loader.LoadRepoManifest(ctx, repo)
	if err != nil {
		t.Fatalf("second LoadRepoManifest failed: %v", err)
	}
	if m2.ManifestHash == m1.ManifestHash {
		t.Fatalf("manifest_hash did not change after SOUL.md modification: %s", m2.ManifestHash)
	}

	// Symlink inside .conduit/ pointing outside must be rejected.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, ".conduit", "bots", "coder", "escape.yaml")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := loader.LoadRepoManifest(ctx, repo); !errors.Is(err, bots.ErrSymlinkEscape) {
		t.Fatalf("expected ErrSymlinkEscape, got %v", err)
	}
}

func TestLocalStorePerProjectMemoryIsolationAndMappings(t *testing.T) {
	ctx := context.Background()
	store := NewLocalStore(t.TempDir())

	// Write global + project A + project B Bot Memory for @coder.
	if _, err := store.WriteMemoryFile(ctx, "coder", bots.MemoryScopeGlobal, "", "global note"); err != nil {
		t.Fatalf("write global: %v", err)
	}
	pA, err := store.WriteMemoryFile(ctx, "coder", bots.MemoryScopeProject, "/repos/project-a", "proj-a note")
	if err != nil {
		t.Fatalf("write proj-a: %v", err)
	}
	pB, err := store.WriteMemoryFile(ctx, "coder", bots.MemoryScopeProject, "/repos/project-b", "proj-b note")
	if err != nil {
		t.Fatalf("write proj-b: %v", err)
	}
	if pA == pB {
		t.Fatalf("project memory paths collided: %s", pA)
	}

	gotA, _, foundA, err := store.ReadMemoryFile(ctx, "coder", bots.MemoryScopeProject, "/repos/project-a")
	if err != nil || !foundA || gotA != "proj-a note" {
		t.Fatalf("proj-a read = (%q, %v, %v)", gotA, foundA, err)
	}
	gotB, _, foundB, err := store.ReadMemoryFile(ctx, "coder", bots.MemoryScopeProject, "/repos/project-b")
	if err != nil || !foundB || gotB != "proj-b note" {
		t.Fatalf("proj-b read = (%q, %v, %v)", gotB, foundB, err)
	}
	gotGlobal, _, foundG, err := store.ReadMemoryFile(ctx, "coder", bots.MemoryScopeGlobal, "")
	if err != nil || !foundG || gotGlobal != "global note" {
		t.Fatalf("global read = (%q, %v, %v)", gotGlobal, foundG, err)
	}

	// Local mappings round-trip.
	cfg := bots.LocalMappingConfig{
		SchemaVersion: bots.CurrentMappingSchemaVersion,
		Tiers: map[bots.ModelTier]bots.LocalMappingEntry{
			bots.TierBalanced: {HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"},
		},
	}
	if err := store.WriteLocalMappings(ctx, cfg); err != nil {
		t.Fatalf("WriteLocalMappings: %v", err)
	}
	loaded, found, err := store.ReadLocalMappings(ctx)
	if err != nil || !found || loaded.Tiers[bots.TierBalanced].ModelID != "gpt-5.3-codex" {
		t.Fatalf("ReadLocalMappings = (%+v, %v, %v)", loaded, found, err)
	}
}

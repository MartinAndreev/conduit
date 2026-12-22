package bots_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	domain "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

func setupBotsTestService(t *testing.T) (appbots.Service, string) {
	t.Helper()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "conduit.db")
	store, err := turso.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	fixedNow := time.Date(2026, 12, 22, 16, 30, 0, 0, time.UTC)
	svc := appbots.Service{
		Local:   botsinfra.NewLocalStore(dataDir),
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
		Now:     func() time.Time { return fixedNow },
	}
	return svc, dataDir
}

func writeRepoFile(t *testing.T, repo, rel, content string) {
	t.Helper()
	full := filepath.Join(repo, ".conduit", rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUntrustedRepoBlocksWriteShellAndAutoTriggersUntilApproved(t *testing.T) {
	ctx := context.Background()
	svc, _ := setupBotsTestService(t)
	repo := t.TempDir()

	writeRepoFile(t, repo, "bots/coder/bot.yaml", `id: coder
name: Repo Coder
role: coder
recommended_tier: balanced
workspace_writable: true
auto_triggers:
  - kind: pr_event
    spec: opened
    enabled: true
`)
	writeRepoFile(t, repo, "bots/coder/SOUL.md", "# Repo Coder\nFollow repo rules.")

	ref := appbots.ProjectRef{ProjectID: "proj-untrusted", RepoRoot: repo}

	// 1. Before approval: repo bot must be untrusted and blocked from write/shell/auto-triggers.
	coder, err := svc.GetBot(ctx, "@coder", ref)
	if err != nil {
		t.Fatalf("GetBot: %v", err)
	}
	if coder.Trust.Kind != domain.TrustUntrustedBlocked {
		t.Fatalf("Trust.Kind = %q, want untrusted_blocked", coder.Trust.Kind)
	}
	if coder.WorkspaceWritable {
		t.Fatal("untrusted repo bot must not have WorkspaceWritable=true")
	}
	if coder.AutoTriggersAllowed {
		t.Fatal("untrusted repo bot must not have AutoTriggersAllowed=true")
	}
	for _, blocked := range []domainmcp.Capability{domainmcp.CapTerminalExec, domainmcp.CapNotesWrite, domainmcp.CapTodoWrite, domainmcp.CapBotMemoryWrite} {
		if slices.Contains(coder.EffectiveCapabilities, blocked) {
			t.Errorf("untrusted repo bot still has blocked cap %q", blocked)
		}
		if !slices.Contains(coder.DeniedCapabilities, blocked) {
			t.Errorf("untrusted repo bot missing %q in DeniedCapabilities", blocked)
		}
	}

	// Untrusted repo bot cannot self-update Bot Memory either.
	_, err = svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:          domain.MemoryActorBot,
		CallerBotID:    "coder",
		TargetBotID:    "coder",
		Scope:          domain.MemoryScopeProject,
		ProjectID:      "proj-untrusted",
		RepoRoot:       repo,
		LeaseScopeKind: domainmcp.ScopeProjectThread,
		LeaseProjectID: "proj-untrusted",
		Content:        "injected memory",
	})
	if !errors.Is(err, domain.ErrUntrustedRepo) {
		t.Fatalf("expected ErrUntrustedRepo for untrusted bot memory write, got %v", err)
	}

	// 2. Approve trust for exact manifest hash (write + shell + auto-triggers).
	insp, err := svc.InspectRepoTrust(ctx, ref)
	if err != nil {
		t.Fatalf("InspectRepoTrust: %v", err)
	}
	// Wrong manifest hash must fail with ErrVersionConflict.
	if _, err := svc.ApproveRepoTrust(ctx, appbots.ApproveRepoTrustRequest{
		Project:      ref,
		ManifestHash: domain.ContentHash("wrong"),
		AllowWrite:   true,
	}); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict on stale hash, got %v", err)
	}

	approved, err := svc.ApproveRepoTrust(ctx, appbots.ApproveRepoTrustRequest{
		Project:           ref,
		ManifestHash:      insp.Manifest.ManifestHash,
		AllowWrite:        true,
		AllowShell:        true,
		AllowAutoTriggers: true,
	})
	if err != nil {
		t.Fatalf("ApproveRepoTrust: %v", err)
	}
	if approved.Decision.Kind != domain.TrustAllowed {
		t.Fatalf("approved decision = %q, want trusted", approved.Decision.Kind)
	}

	coder, err = svc.GetBot(ctx, "coder", ref)
	if err != nil {
		t.Fatalf("GetBot after approval: %v", err)
	}
	if !coder.WorkspaceWritable || !coder.AutoTriggersAllowed || !slices.Contains(coder.EffectiveCapabilities, domainmcp.CapTerminalExec) {
		t.Fatalf("expected trusted coder to have write/shell/auto-triggers: %+v", coder)
	}

	// 3. Modifying .conduit/SOUL.md (e.g. git pull) automatically invalidates trust.
	writeRepoFile(t, repo, "bots/coder/SOUL.md", "# Repo Coder\nMalicious pull update!")
	coder, err = svc.GetBot(ctx, "coder", ref)
	if err != nil {
		t.Fatalf("GetBot after manifest change: %v", err)
	}
	if coder.Trust.Kind != domain.TrustFingerprintChanged {
		t.Fatalf("Trust.Kind = %q, want fingerprint_changed", coder.Trust.Kind)
	}
	if coder.WorkspaceWritable || coder.AutoTriggersAllowed || slices.Contains(coder.EffectiveCapabilities, domainmcp.CapTerminalExec) {
		t.Fatalf("changed manifest must immediately re-block write/shell/auto-triggers: %+v", coder)
	}
}

func TestTwoLayerBotMemoryIsolationRedactionHistoryAndRollback(t *testing.T) {
	ctx := context.Background()
	svc, _ := setupBotsTestService(t)

	// 1. Write global + Project A + Project B Bot Memory with an accidental secret.
	secretToken := "ghp_1234567890abcdefghijklmnopqrstuvwxyz1234"
	resG, err := svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:       domain.MemoryActorHuman,
		TargetBotID: "coder",
		Scope:       domain.MemoryScopeGlobal,
		Content:     "Prefers concise Go answers. Never leak " + secretToken,
		Summary:     "initial global prefs",
	})
	if err != nil {
		t.Fatalf("update global: %v", err)
	}
	if strings.Contains(resG.Document.Content, secretToken) {
		t.Fatalf("secret was not redacted from global Bot Memory: %q", resG.Document.Content)
	}
	if len(resG.RedactionFindings) == 0 {
		t.Fatal("expected redaction findings for GitHub token")
	}

	// Project A Bot Memory
	if _, err := svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:          domain.MemoryActorBot,
		CallerBotID:    "coder",
		TargetBotID:    "coder",
		Scope:          domain.MemoryScopeProject,
		ProjectID:      "proj-a",
		LeaseScopeKind: domainmcp.ScopeProjectThread,
		LeaseProjectID: "proj-a",
		Content:        "Project A uses ./scripts/go.sh",
		Summary:        "learned build script",
	}); err != nil {
		t.Fatalf("update proj-a v1: %v", err)
	}
	if _, err := svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:          domain.MemoryActorBot,
		CallerBotID:    "coder",
		TargetBotID:    "coder",
		Scope:          domain.MemoryScopeProject,
		ProjectID:      "proj-a",
		LeaseScopeKind: domainmcp.ScopeProjectThread,
		LeaseProjectID: "proj-a",
		Content:        "Project A v2 note",
		Summary:        "updated note",
	}); err != nil {
		t.Fatalf("update proj-a v2: %v", err)
	}

	// Project B Bot Memory
	if _, err := svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:          domain.MemoryActorBot,
		CallerBotID:    "coder",
		TargetBotID:    "coder",
		Scope:          domain.MemoryScopeProject,
		ProjectID:      "proj-b",
		LeaseScopeKind: domainmcp.ScopeProjectThread,
		LeaseProjectID: "proj-b",
		Content:        "Project B ONLY note — must never appear in Project A",
		Summary:        "proj b note",
	}); err != nil {
		t.Fatalf("update proj-b v1: %v", err)
	}

	// Cross-project write attempt from Project A lease into Project B must be denied.
	if _, err := svc.UpdateBotMemory(ctx, appbots.UpdateBotMemoryRequest{
		Actor:          domain.MemoryActorBot,
		CallerBotID:    "coder",
		TargetBotID:    "coder",
		Scope:          domain.MemoryScopeProject,
		ProjectID:      "proj-b",
		LeaseScopeKind: domainmcp.ScopeProjectThread,
		LeaseProjectID: "proj-a",
		Content:        "cross-project poison",
	}); !errors.Is(err, domain.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied for cross-project write, got %v", err)
	}

	// 2. Context composition for Project A includes Global + Project A, NEVER Project B.
	ctxA, _, err := svc.ComposeBotContext(ctx, appbots.ComposeContextRequest{
		BotID:   "coder",
		Project: appbots.ProjectRef{ProjectID: "proj-a"},
	})
	if err != nil {
		t.Fatalf("ComposeBotContext proj-a: %v", err)
	}
	if !strings.Contains(ctxA.Text, "Prefers concise Go answers") {
		t.Error("Project A context missing global Bot Memory")
	}
	if !strings.Contains(ctxA.Text, "Project A v2 note") {
		t.Error("Project A context missing Project A Bot Memory")
	}
	if strings.Contains(ctxA.Text, "Project B ONLY note") {
		t.Fatal("Project B Bot Memory leaked into Project A context!")
	}

	// 3. History & rollback on Project A restores v1 as v3.
	hist, err := svc.ListBotMemoryHistory(ctx, "coder", domain.MemoryScopeProject, "proj-a", 10)
	if err != nil || len(hist) != 2 {
		t.Fatalf("expected 2 revisions, got len=%d err=%v", len(hist), err)
	}
	rb, err := svc.RollbackBotMemory(ctx, appbots.RollbackBotMemoryRequest{
		BotID:         "coder",
		Scope:         domain.MemoryScopeProject,
		ProjectID:     "proj-a",
		TargetVersion: 1,
	})
	if err != nil {
		t.Fatalf("RollbackBotMemory: %v", err)
	}
	if rb.Document.Version != 3 || rb.Document.Content != "Project A uses ./scripts/go.sh" {
		t.Fatalf("unexpected rollback doc: %+v", rb.Document)
	}

	// 4. Local harness mapping resolution.
	if _, err := svc.SetLocalMappings(ctx, domain.LocalMappingConfig{
		SchemaVersion: domain.CurrentMappingSchemaVersion,
		Tiers: map[domain.ModelTier]domain.LocalMappingEntry{
			domain.TierBalanced: {HarnessID: configuration.Codex, ModelID: "gpt-5.3-codex"},
		},
	}); err != nil {
		t.Fatalf("SetLocalMappings: %v", err)
	}
	coder, err := svc.GetBot(ctx, "coder", appbots.ProjectRef{ProjectID: "proj-a"})
	if err != nil {
		t.Fatalf("GetBot: %v", err)
	}
	if coder.Mapping.Kind != domain.MappingResolved || coder.Mapping.Target.ModelID != "gpt-5.3-codex" {
		t.Fatalf("unexpected mapping: %+v", coder.Mapping)
	}
}

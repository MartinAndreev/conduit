package httpapi_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/configuration"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type testDataDirLocker struct{ paths lock.Paths }

func (l testDataDirLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

func TestDaemonBotsTrustAndTwoLayerMemoryAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-bots-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	dataDir := filepath.Join(home, ".conduit")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     testDataDirLocker{paths: paths},
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	botsSvc := appbots.Service{
		Local:   botsinfra.NewLocalStore(dataDir),
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
		PublishLive: func(kind string, payload any) {
			_, _ = svc.Bus().Publish(kind, payload)
		},
	}
	svc.SetBots(botsSvc)

	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	cl, err := client.New(info, client.Options{PreferUnixSocket: false})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	// Seed a repo with .conduit/ bots.
	repo := t.TempDir()
	botDir := filepath.Join(repo, ".conduit", "bots", "coder")
	if err := os.MkdirAll(botDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "bot.yaml"), []byte("id: coder\nrole: coder\nrecommended_tier: balanced\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "SOUL.md"), []byte("# Repo Coder"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Subscribe to WS events to verify live delivery of trust & memory events.
	sub, err := cl.SubscribeEvents(ctx, client.SubscribeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	// 1. Default bots + untrusted repo state.
	list, err := cl.ListBots(ctx, "proj-1", repo)
	if err != nil {
		t.Fatalf("ListBots: %v", err)
	}
	if len(list) != 5 {
		t.Fatalf("expected 5 default bots, got %d", len(list))
	}
	coder, err := cl.GetBot(ctx, "coder", "proj-1", repo)
	if err != nil {
		t.Fatalf("GetBot: %v", err)
	}
	if coder.Trust.Kind != domainbots.TrustUntrustedBlocked || coder.WorkspaceWritable {
		t.Fatalf("expected untrusted read-only coder, got %+v", coder)
	}

	// 2. Inspect & Approve repo trust over HTTP API.
	insp, err := cl.InspectRepoTrust(ctx, "proj-1", repo)
	if err != nil {
		t.Fatalf("InspectRepoTrust: %v", err)
	}
	approved, err := cl.ApproveRepoTrust(ctx, "proj-1", repo, insp.Manifest.ManifestHash, true, true, false)
	if err != nil {
		t.Fatalf("ApproveRepoTrust: %v", err)
	}
	if approved.Decision.Kind != domainbots.TrustAllowed || !approved.Decision.WorkspaceWritable || approved.Decision.AutoTriggersAllowed {
		t.Fatalf("unexpected approved trust: %+v", approved.Decision)
	}

	// 3. 2-layer Bot Memory update + history + rollback + mappings.
	if _, err := cl.UpdateBotMemory(ctx, "coder", domainbots.MemoryScopeProject, "proj-1", "v1 note", "init"); err != nil {
		t.Fatalf("UpdateBotMemory v1: %v", err)
	}
	if _, err := cl.UpdateBotMemory(ctx, "coder", domainbots.MemoryScopeProject, "proj-1", "v2 note", "edit"); err != nil {
		t.Fatalf("UpdateBotMemory v2: %v", err)
	}
	revs, err := cl.ListBotMemoryHistory(ctx, "coder", domainbots.MemoryScopeProject, "proj-1", 10)
	if err != nil || len(revs) != 2 {
		t.Fatalf("ListBotMemoryHistory: len=%d err=%v", len(revs), err)
	}
	rb, err := cl.RollbackBotMemory(ctx, "coder", domainbots.MemoryScopeProject, "proj-1", 1, "restore v1")
	if err != nil || rb.Document.Version != 3 || rb.Document.Content != "v1 note" {
		t.Fatalf("RollbackBotMemory: %+v err=%v", rb, err)
	}

	if _, err := cl.SetLocalMappings(ctx, domainbots.LocalMappingConfig{
		SchemaVersion: domainbots.CurrentMappingSchemaVersion,
		Tiers: map[domainbots.ModelTier]domainbots.LocalMappingEntry{
			domainbots.TierBalanced: {HarnessID: configuration.Claude, ModelID: "claude-sonnet-4-5"},
		},
	}); err != nil {
		t.Fatalf("SetLocalMappings: %v", err)
	}

	// Verify WS stream received repo_trust.updated, bot_memory.updated, and bots.updated.
	seen := map[string]bool{}
	deadline := time.After(3 * time.Second)
	for !(seen[domain.KindRepoTrustUpdated] && seen[domain.KindBotMemoryUpdated] && seen[domain.KindBotsUpdated]) {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for WS events, saw %+v", seen)
		default:
			env, err := sub.Next(ctx)
			if err != nil {
				t.Fatalf("WS Next: %v", err)
			}
			seen[env.Kind] = true
		}
	}
}

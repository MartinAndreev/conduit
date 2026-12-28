package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const databasePassword = "c0rrect-horse"

// watchedStore is a keychain that remembers which entries it has.
type watchedStore struct {
	*credentialsinfra.MemoryStore
	mu      sync.Mutex
	entries map[string]string
}

func (s *watchedStore) Set(ctx context.Context, id, account, secret string) error {
	err := s.MemoryStore.Set(ctx, id, account, secret)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.entries[id] = secret
	}
	return err
}

func (s *watchedStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	delete(s.entries, id)
	s.mu.Unlock()
	return s.MemoryStore.Delete(ctx, id)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type databaseFixture struct {
	*fixture
	store *watchedStore
	log   string
}

func newDatabaseFixture(t *testing.T) *databaseFixture {
	log := filepath.Join(t.TempDir(), "executed")
	t.Setenv(fakeDatabaseEnv, log)
	f := &databaseFixture{fixture: newFixture(t), log: log, store: &watchedStore{
		MemoryStore: credentialsinfra.NewMemoryStore(), entries: map[string]string{},
	}}
	f.cfg.Launcher = nil
	f.cfg.Credentials = appcredentials.NewService(appcredentials.Config{Store: f.store})
	f.write("plugin.json", fakeDatabaseManifest())
	return f
}

func (f *databaseFixture) run(svc *Service) {
	f.t.Helper()
	snap, err := svc.Get(fakeDatabaseID)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = svc.Approve(context.Background(), fakeDatabaseID, snap.Approval.ContentHash); err != nil {
		f.t.Fatal(err)
	}
	if snap, err = svc.SetEnabled(context.Background(), fakeDatabaseID, true); err != nil || snap.State != domain.StateRunning {
		f.t.Fatalf("enable: %s, %v", snap.State, err)
	}
}

type databaseState struct {
	Open      []string
	Inherited string
}

func (f *databaseFixture) state(svc *Service) databaseState {
	f.t.Helper()
	raw, err := svc.CallBackend(context.Background(), fakeDatabaseID, "db.state", nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if strings.Contains(string(raw), databasePassword) {
		f.t.Fatalf("a secret is in the answer to a panel: %s", raw)
	}
	var state databaseState
	_ = json.Unmarshal(raw, &state)
	return state
}

func (f *databaseFixture) wantOpen(svc *Service, want ...string) {
	f.t.Helper()
	if got := f.state(svc).Open; strings.Join(got, "|") != strings.Join(want, "|") {
		f.t.Fatalf("the process has %q, want %q", got, want)
	}
}

func production() ConnectionInput {
	return ConnectionInput{Name: "Production", Fields: map[string]any{"host": "db.local"}, Secrets: map[string]string{"password": databasePassword}}
}

func TestConnectionLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()

	if _, err := svc.CreateConnection(ctx, fakeDatabaseID, production()); !errors.Is(err, ErrPluginUntrusted) {
		t.Fatalf("a plugin without an approval got a connection: %v", err)
	}
	f.run(svc)
	created, err := svc.CreateConnection(ctx, fakeDatabaseID, production())
	if err != nil {
		t.Fatal(err)
	}
	if created.Access != domain.AccessRead || created.SecretRef != "" || len(created.SecretFields) != 1 {
		t.Fatalf("created %+v", created)
	}
	f.wantOpen(svc, "Production read db.local [REDACTED]")
	if inherited := f.state(svc).Inherited; strings.Contains(inherited, "REDACTED") || !strings.Contains(inherited, fakeDatabaseEnv) {
		t.Fatalf("a secret came through the environment or the arguments: %s", inherited)
	}
	raw, _ := os.ReadFile(f.cfg.StatePath)
	if !strings.Contains(string(raw), "db.local") || strings.Contains(string(raw), databasePassword) {
		t.Fatalf("the state file is wrong: %s", raw)
	}
	accounts, _ := f.cfg.Credentials.ListStatus(ctx)
	for _, account := range accounts {
		if strings.HasPrefix(account.Provider, rules.ConnectionSecretPrefix) {
			t.Fatal("the secret of a connection is in the list of accounts")
		}
	}

	var refused *ConnectionAccessError
	if _, err := svc.SetConnectionAccess(ctx, fakeDatabaseID, created.ID, domain.AccessWrite, false); !errors.As(err, &refused) {
		t.Fatalf("writing went on without a confirmation: %v", err)
	}
	f.wantOpen(svc, "Production read db.local [REDACTED]")
	if _, err := svc.SetConnectionAccess(ctx, fakeDatabaseID, created.ID, domain.AccessWrite, true); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(svc, "Production write db.local [REDACTED]")
	if snap, _ := svc.Get(fakeDatabaseID); len(snap.WritableConnections) != 1 {
		t.Fatalf("the plugin does not show that it can write: %+v", snap.WritableConnections)
	}

	// A new name keeps the secret and the access. Another host does not keep writing.
	renamed, err := svc.UpdateConnection(ctx, fakeDatabaseID, created.ID, ConnectionInput{Name: "Main", Fields: map[string]any{"host": "db.local"}})
	if err != nil || renamed.Access != domain.AccessWrite {
		t.Fatalf("renamed %+v, %v", renamed, err)
	}
	f.wantOpen(svc, "Main write db.local [REDACTED]")
	moved, err := svc.UpdateConnection(ctx, fakeDatabaseID, created.ID, ConnectionInput{
		Name: "Main", Fields: map[string]any{"host": "other.local"}, Secrets: map[string]string{"password": "another-password"},
	})
	if err != nil || moved.Access != domain.AccessRead {
		t.Fatalf("moved %+v, %v", moved, err)
	}
	if len(f.store.entries) != 1 {
		t.Fatalf("old secrets stay in the keychain: %d entries", len(f.store.entries))
	}
	var invalid *ConnectionError
	if _, err := svc.UpdateConnection(ctx, fakeDatabaseID, created.ID, ConnectionInput{
		Name: "Main", Fields: map[string]any{"host": "other.local"}, Secrets: map[string]string{"password": ""},
	}); !errors.As(err, &invalid) || invalid.Decision.Field != "password" {
		t.Fatalf("a required secret was removed: %v", err)
	}

	_ = svc.Shutdown(ctx)
	second := f.open()
	f.wait("the process after a restart", func() bool {
		snap, _ := second.Get(fakeDatabaseID)
		return snap.State == domain.StateRunning
	})
	f.wantOpen(second, "Main read other.local [REDACTED]")

	if err := second.DeleteConnection(ctx, fakeDatabaseID, created.ID); err != nil {
		t.Fatal(err)
	}
	f.wantOpen(second)
	if len(f.store.entries) != 0 {
		t.Fatalf("a deleted connection left its secret: %v", len(f.store.entries))
	}
	if err := second.DeleteConnection(ctx, fakeDatabaseID, created.ID); !errors.Is(err, ErrConnectionNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
}

func TestFailedSaveKeepsTheOldConnection(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()
	f.run(svc)
	created, err := svc.CreateConnection(ctx, fakeDatabaseID, production())
	if err != nil {
		t.Fatal(err)
	}
	// A folder in the place of the state file makes every save fail.
	if err := errors.Join(os.Remove(f.cfg.StatePath), os.MkdirAll(filepath.Join(f.cfg.StatePath, "x"), 0o755)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetConnectionAccess(ctx, fakeDatabaseID, created.ID, domain.AccessWrite, true); err == nil {
		t.Fatal("the change was not saved, but there is no error")
	}
	if _, err := svc.UpdateConnection(ctx, fakeDatabaseID, created.ID, ConnectionInput{
		Name: "New", Fields: map[string]any{"host": "x"}, Secrets: map[string]string{"password": "new-password"},
	}); err == nil {
		t.Fatal("the change was not saved, but there is no error")
	}
	f.wantOpen(svc, "Production read db.local [REDACTED]")
	if len(f.store.entries) != 1 {
		t.Fatalf("the keychain has %d entries", len(f.store.entries))
	}
	for _, secret := range f.store.entries {
		if !strings.Contains(secret, databasePassword) {
			t.Fatal("the old secret is gone")
		}
	}
}

// Another part of Conduit saves the state between a change of a connection and
// the news that its own save failed, so the file has the change that is taken back.
func TestAChangeThatIsTakenBackLeavesNoLostSecret(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()
	f.run(svc)
	one, err := svc.CreateConnection(ctx, fakeDatabaseID, production())
	if err != nil {
		t.Fatal(err)
	}
	state, err := svc.connection(fakeDatabaseID, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := state.current
	next.Name, next.SecretRef = "New", "plugins/connection/new"

	block := func() { t.Helper(); must(t, os.Remove(f.cfg.StatePath)); must(t, os.MkdirAll(filepath.Join(f.cfg.StatePath, "x"), 0o755)) }
	block()
	svc.mu.Lock()
	svc.savedRevision = svc.connectionRevision + 1
	svc.mu.Unlock()
	if _, err := svc.saveConnection(fakeDatabaseID, one.ID, state.current, &next); !errors.Is(err, errMayBeSaved) {
		t.Fatalf("the file may still name the new secret: %v", err)
	}
	if got, _ := svc.connection(fakeDatabaseID, one.ID); got.current.SecretRef != state.current.SecretRef {
		t.Fatal("the change was not taken back")
	}
	must(t, os.RemoveAll(f.cfg.StatePath))
	if err := svc.saveState(); err != nil {
		t.Fatal(err)
	}
	records, err := readState(f.cfg.StatePath)
	if err != nil || records[fakeDatabaseID].Connections[0].SecretRef != state.current.SecretRef {
		t.Fatalf("the file names %q, %v", records[fakeDatabaseID].Connections[0].SecretRef, err)
	}
}

func TestManyChangesWithFailingSavesKeepEverySecret(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()
	f.run(svc)
	var ids []string
	for _, name := range []string{"One", "Two"} {
		in := production()
		in.Name = name
		created, err := svc.CreateConnection(ctx, fakeDatabaseID, in)
		must(t, err)
		ids = append(ids, created.ID)
	}
	stop, flipped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(flipped)
		folder := filepath.Dir(f.cfg.StatePath)
		defer os.Chmod(folder, 0o700)
		for {
			select {
			case <-stop:
				return
			default:
				_ = os.Chmod(folder, 0o500)
				_ = os.Chmod(folder, 0o700)
			}
		}
	}()
	var changes sync.WaitGroup
	for i, id := range ids {
		changes.Go(func() {
			for round := range 60 {
				_, _ = svc.UpdateConnection(ctx, fakeDatabaseID, id, ConnectionInput{
					Name: fmt.Sprintf("n%d", i), Fields: map[string]any{"host": "x"},
					Secrets: map[string]string{"password": fmt.Sprintf("secret-%d-%d", i, round)},
				})
			}
		})
	}
	changes.Wait()
	close(stop)
	<-flipped
	must(t, svc.saveState())
	records, err := readState(f.cfg.StatePath)
	must(t, err)
	for _, connection := range records[fakeDatabaseID].Connections {
		if _, err := svc.connectionSecrets(ctx, connection); err != nil {
			t.Errorf("connection %s names a secret that is gone: %v", connection.Name, err)
		}
	}
}

func TestRemovingAPluginForgetsItsConnections(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()
	f.run(svc)
	for _, name := range []string{"One", "Two"} {
		in := production()
		in.Name = name
		if _, err := svc.CreateConnection(ctx, fakeDatabaseID, in); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.store.entries) != 2 {
		t.Fatalf("stored secrets: %d", len(f.store.entries))
	}
	if err := svc.Remove(ctx, fakeDatabaseID, Removal{DeleteData: true}); !errors.Is(err, ErrRemovalNeedsHuman) {
		t.Fatalf("removed without a person: %v", err)
	}
	if snap, err := svc.Get(fakeDatabaseID); err != nil || !snap.Trusted || len(f.store.entries) != 2 {
		t.Fatalf("a refused removal changed something: %+v, %d secrets, %v", snap.Approval, len(f.store.entries), err)
	}
	if err := svc.Remove(ctx, fakeDatabaseID, Removal{ByHuman: true}); err != nil {
		t.Fatal(err)
	}
	records, err := readState(f.cfg.StatePath)
	if err != nil || len(records[fakeDatabaseID].Connections) != 0 || len(f.store.entries) != 0 {
		t.Fatalf("left %d connections and %d secrets, %v", len(records[fakeDatabaseID].Connections), len(f.store.entries), err)
	}
}

func TestCallBackendAllowsOnlyDeclaredMethodsOfARunningPlugin(t *testing.T) {
	ctx := context.Background()
	f := newDatabaseFixture(t)
	svc := f.open()
	want := func(pluginID, method, params string, code domain.CallErrorCode) {
		t.Helper()
		var call *domain.CallError
		if _, err := svc.CallBackend(ctx, pluginID, method, json.RawMessage(params)); !errors.As(err, &call) || call.Code != code {
			t.Fatalf("%s/%s: got %v, want %s", pluginID, method, err, code)
		}
	}
	want(fakeDatabaseID, "db.query", `{}`, domain.CallUnavailable)
	f.run(svc)
	if raw, err := svc.CallBackend(ctx, fakeDatabaseID, "db.query", json.RawMessage(`{"n":12345678901234567890}`)); err != nil || string(raw) != `{"rows":[{"n":12345678901234567890}]}` {
		t.Fatalf("got %s, %v", raw, err)
	}
	want("acme.missing", "db.query", `{}`, domain.CallUnavailable)
	want(fakeDatabaseID, "health.ping", `{}`, domain.CallMethodNotDeclared)
	want(fakeDatabaseID, "connections.open", `{}`, domain.CallMethodNotDeclared)
	want(fakeDatabaseID, "db.query", `{"a":`, domain.CallInvalidParams)
	if _, err := svc.SetEnabled(ctx, fakeDatabaseID, false); err != nil {
		t.Fatal(err)
	}
	want(fakeDatabaseID, "db.query", `{}`, domain.CallUnavailable)
}

func TestDeclaredReadMethodOfAnMCPServerMustBeReadOnly(t *testing.T) {
	m := domain.Manifest{ID: "acme.mcp", Backend: &domain.BackendLayerSpec{Transport: domain.TransportMCPStdio, Methods: []domain.MethodSpec{
		{Name: "rows", Access: domain.AccessRead}, {Name: "drop", Access: domain.AccessRead}, {Name: "write", Access: domain.AccessWrite},
	}}}
	tools := []domain.ServerTool{{Name: "rows", Access: domain.AccessRead}, {Name: "drop", Access: domain.AccessWrite}, {Name: "write"}, {Name: "other", Access: domain.AccessRead}}
	for method, allowed := range map[string]bool{"rows": true, "drop": false, "write": true, "other": false} {
		if err := checkDeclared(m, method, tools); (err == nil) != allowed {
			t.Errorf("%s: %v", method, err)
		}
	}
}

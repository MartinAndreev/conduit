package pluginsinfra

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func change(id string, revision uint64, access plugins.AccessMode, password string) ConnectionChange {
	return ConnectionChange{Revision: revision, OpenConnection: plugins.OpenConnection{
		ID: id, Name: id, Access: access, Fields: map[string]any{"host": "db.local", "password": password}, Secrets: []string{password},
	}}
}

func waitConnection(t *testing.T, host *ProcessHost, id string, want plugins.ConnectionState) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		state, problem := host.ConnectionStatus(id)
		if state == want {
			return problem
		}
		if time.Now().After(deadline) {
			t.Fatalf("connection %s is %s (%s), want %s", id, state, problem, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func openInFake(t *testing.T, host *ProcessHost) map[string]plugins.OpenConnection {
	t.Helper()
	out := map[string]plugins.OpenConnection{}
	if err := host.Call(t.Context(), "connections", nil, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestConnectionsOpenBeforeTheFirstCall(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin", load: func(_ context.Context, apply func(ConnectionChange)) {
		time.Sleep(50 * time.Millisecond)
		apply(change("one", 1, plugins.AccessRead, "first-password"))
		apply(change("two", 1, plugins.AccessWrite, "second-password"))
		missing := change("three", 1, plugins.AccessRead, "third-password")
		missing.Problem = "its secret is gone"
		apply(missing)
		apply(change("broken", 1, plugins.AccessRead, "fourth-password"))
	}})

	got := seen(t, host)
	if want := []string{"connections.open", "connections.open", "connections.open", "seen"}; !slices.Equal(got.Methods, want) {
		t.Fatalf("the process got %v, want %v", got.Methods, want)
	}
	outside, _ := json.Marshal([]any{got.Env, got.Args})
	if strings.Contains(string(outside), "password") || strings.Contains(string(outside), "REDACTED") {
		t.Fatalf("a secret is in the environment or the arguments: %s", outside)
	}
	open := openInFake(t, host)
	if open["one"].Access != plugins.AccessRead || open["two"].Access != plugins.AccessWrite || open["one"].Fields["host"] != "db.local" {
		t.Fatalf("the process has %+v", open)
	}
	if open["one"].Fields["password"] != "[REDACTED]" {
		t.Fatalf("the answer of the plugin was not redacted: %+v", open["one"])
	}
	waitConnection(t, host, "one", plugins.ConnectionOpen)
	if problem := waitConnection(t, host, "three", plugins.ConnectionFailed); problem != "its secret is gone" {
		t.Fatalf("got problem %q", problem)
	}
	if problem := waitConnection(t, host, "broken", plugins.ConnectionFailed); !strings.Contains(problem, "no route") || strings.Contains(problem, "fourth-password") {
		t.Fatalf("got problem %q", problem)
	}
}

func TestOlderConnectionChangeNeverWins(t *testing.T) {
	host, _ := startFake(t, fakeOptions{mode: "plugin"})
	host.ApplyConnection(change("db", 5, plugins.AccessWrite, "password-one"))
	host.ApplyConnection(change("db", 7, plugins.AccessRead, "password-two"))
	host.ApplyConnection(change("db", 6, plugins.AccessWrite, "password-one"))
	if got := openInFake(t, host)["db"].Access; got != plugins.AccessRead {
		t.Fatalf("the process has access %q after writing was turned off", got)
	}
	got := seen(t, host)
	want := []string{"connections.open", "connections.close", "connections.open", "connections", "seen"}
	if !slices.Equal(got.Methods, want) {
		t.Fatalf("the process got %v, want %v", got.Methods, want)
	}

	host.ApplyConnection(ConnectionChange{Revision: 8, Removed: true, OpenConnection: plugins.OpenConnection{ID: "db"}})
	host.ApplyConnection(change("db", 7, plugins.AccessWrite, "password-one"))
	if open := openInFake(t, host); len(open) != 0 {
		t.Fatalf("a deleted connection is still open: %+v", open)
	}
}

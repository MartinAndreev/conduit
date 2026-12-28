package chat_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appprojects "github.com/MartinAndreev/conduit/internal/app/projects"
	domain "github.com/MartinAndreev/conduit/internal/chat"
)

func TestThreadsInheritGlobalAddressing(t *testing.T) {
	ctx := context.Background()
	h := newTestHarness(t, nil)
	global := appprojects.NewSettingsStore(filepath.Join(h.dataDir, "project-settings.json"))
	h.chatSvc.Defaults = global

	open := func(thread string) {
		t.Helper()
		if _, err := h.chatSvc.OpenGroupChat(ctx, "proj-1", thread); err != nil {
			t.Fatal(err)
		}
	}
	wantMode := func(thread string, mode domain.DefaultAddressingMode) {
		t.Helper()
		got, err := h.chatSvc.GetThreadSettings(ctx, "proj-1", thread)
		if err != nil || got.DefaultAddressing != mode {
			t.Fatalf("%s addressing = (%q, %v), want %q", thread, got.DefaultAddressing, err, mode)
		}
	}
	setGlobal := func(mode domain.DefaultAddressingMode) {
		t.Helper()
		if err := global.SetChatDefaults(domain.GroupChatDefaults{DefaultAddressing: mode}); err != nil {
			t.Fatal(err)
		}
	}

	open("existing")
	setGlobal(domain.DefaultAddressExplicit)

	wantMode("existing", domain.DefaultAddressAll)
	wantMode("unopened", domain.DefaultAddressExplicit)
	open("new")
	wantMode("new", domain.DefaultAddressExplicit)

	all := domain.DefaultAddressAll
	if _, err := h.chatSvc.UpdateThreadSettings(ctx, appchat.UpdateThreadSettingsRequest{ProjectID: "proj-1", ThreadID: "chosen", DefaultAddressing: &all}); err != nil {
		t.Fatal(err)
	}
	open("chosen")
	wantMode("chosen", domain.DefaultAddressAll)

	setGlobal(domain.DefaultAddressAll)
	wantMode("new", domain.DefaultAddressExplicit)
}

func TestDamagedSettingsFileStillOpensChats(t *testing.T) {
	h := newTestHarness(t, nil)
	path := filepath.Join(h.dataDir, "project-settings.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.chatSvc.Defaults = appprojects.NewSettingsStore(path)

	if _, err := h.chatSvc.OpenGroupChat(context.Background(), "proj-1", "thread"); err != nil {
		t.Fatal(err)
	}
}

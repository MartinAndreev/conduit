package projects_test

import (
	"path/filepath"
	"testing"

	appprojects "github.com/MartinAndreev/conduit/internal/app/projects"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domain "github.com/MartinAndreev/conduit/internal/projects"
)

func TestChatDefaultsSurviveReopenAndProjectWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project-settings.json")
	store := appprojects.NewSettingsStore(path)
	if got, err := store.ChatDefaults(); err != nil || got.DefaultAddressing != domainchat.DefaultAddressAll {
		t.Fatalf("unsaved defaults = (%+v, %v)", got, err)
	}
	want := domainchat.GroupChatDefaults{DefaultAddressing: domainchat.DefaultAddressBot, DefaultBotID: "assistant"}
	if err := store.SetChatDefaults(want); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upsert(domain.ProjectSettings{ProjectID: "p1", DisplayName: "One"}); err != nil {
		t.Fatal(err)
	}
	reopened := appprojects.NewSettingsStore(path)
	if got, err := reopened.ChatDefaults(); err != nil || got != want {
		t.Fatalf("reopened defaults = (%+v, %v)", got, err)
	}
	if got := reopened.Get("p1").DisplayName; got != "One" {
		t.Fatalf("display name = %q", got)
	}
}

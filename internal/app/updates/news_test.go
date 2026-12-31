package updates_test

import (
	"os"
	"path/filepath"
	"testing"

	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
)

func TestNewsAreForUpdatesOnly(t *testing.T) {
	seen := func(dataDir string) string {
		service := appupdates.NewService(appupdates.Config{Version: "2.0.0", DataDir: dataDir})
		defer service.Close()
		return service.Status().SeenNews
	}
	start := func(dataDir, version string) string {
		t.Helper()
		if err := appupdates.NoteFirstStart(dataDir, version); err != nil {
			t.Fatal(err)
		}
		return seen(dataDir)
	}

	first := t.TempDir()
	if got := start(first, "1.0.0"); got != "1.0.0" {
		t.Errorf("a first installation has %q as seen", got)
	}
	if got := start(first, "2.0.0"); got != "1.0.0" {
		t.Errorf("an update has %q as seen", got)
	}

	// Versions before this one left no note, only data.
	older := t.TempDir()
	if err := os.WriteFile(filepath.Join(older, "conduit.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(older, "2.0.0"); got != "" {
		t.Errorf("an update from an older version has %q as seen", got)
	}

	service := appupdates.NewService(appupdates.Config{Version: "2.0.0", DataDir: older})
	defer service.Close()
	if status, err := service.SeeNews("2.0.0"); err != nil || status.SeenNews != "2.0.0" {
		t.Fatalf("%+v %v", status, err)
	}
	if got := seen(older); got != "2.0.0" {
		t.Errorf("the next start has %q as seen", got)
	}
}

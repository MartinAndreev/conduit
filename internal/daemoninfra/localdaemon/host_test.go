//go:build !windows

package localdaemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	app "github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/updates"
)

func serviceWithProgram(t *testing.T, script string) *app.Service {
	t.Helper()
	t.Setenv("SHLVL", "1")
	folder := t.TempDir()
	if script != "" {
		if err := os.WriteFile(filepath.Join(folder, "conduit"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The folder is not there before the first start.
	paths, err := lock.PathsFromDataDir(filepath.Join(t.TempDir(), ".conduit"))
	if err != nil {
		t.Fatal(err)
	}
	return &app.Service{
		Host:         Host{Installation: updates.Installation{Kind: updates.InstallFolder, Root: folder}, Paths: paths, Args: []string{"daemon"}},
		Version:      "0.9.1",
		StartTimeout: 10 * time.Second,
		Poll:         10 * time.Millisecond,
	}
}

func TestTheUserHearsWhatTheDaemonSaidAboutItsEnd(t *testing.T) {
	service := serviceWithProgram(t, "echo \"start $1: the database is damaged\" >&2\nexit 1\n")
	service.Ensure(context.Background())
	if got := service.Status(); got.Problem != app.ProblemNotStarted || got.Detail != "start daemon: the database is damaged" {
		t.Fatalf("%+v", got)
	}
}

func TestAMissingProgramIsNamed(t *testing.T) {
	service := serviceWithProgram(t, "")
	service.Ensure(context.Background())
	if got := service.Status(); got.Problem != app.ProblemNoProgram {
		t.Fatalf("%+v", got)
	}
}

func TestDataInUse(t *testing.T) {
	host := serviceWithProgram(t, "").Host.(Host)
	ctx := context.Background()
	if inUse, err := host.DataInUse(ctx); inUse || err != nil {
		t.Fatal(inUse, err)
	}
	release, taken, err := lock.TryAcquire(ctx, host.Paths.DataDir)
	if err != nil || !taken {
		t.Fatal(taken, err)
	}
	defer func() { _ = release() }()
	if inUse, err := host.DataInUse(ctx); !inUse || err != nil {
		t.Fatal(inUse, err)
	}
}

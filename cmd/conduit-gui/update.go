package main

import (
	"context"
	"log/slog"
	"time"

	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

const updateCheckEvery = 500 * time.Millisecond

// prepareInstallation repairs an update that a crash interrupted, when no daemon
// did it yet, and marks this copy as used by a window. After restart the installed
// window has to open instead. The user must see the error.
func prepareInstallation() (installation updates.Installation, restart bool, err error) {
	installation = updatesinfra.RunningInstallation()
	restart, err = appupdates.Recover(updatesinfra.Recoverer{
		Installation: installation,
		Version:      buildinfo.Version(),
		LockData: func(dataDir string) (func() error, bool, error) {
			return lock.TryAcquire(context.Background(), dataDir)
		},
	})
	if !restart {
		updatesinfra.HoldWindow(installation)
		updatesinfra.MarkRunning()
	}
	return installation, restart, err
}

// closeForUpdate closes the window when an update of this copy asks for it. The
// update opens it again. A request from before the start is not for this window. A
// window with unsaved files stays, and says so, which ends the update.
func closeForUpdate(ctx context.Context, installation updates.Installation, hasUnsavedFiles func() bool, quit func()) {
	area := updatesinfra.AreaOf(installation)
	asked := area.WindowsMustClose()
	ticker := time.NewTicker(updateCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		before := asked
		if asked = area.WindowsMustClose(); !asked || before {
			continue
		}
		if !hasUnsavedFiles() {
			quit()
			return
		}
		if err := area.KeepWindow(); err != nil {
			slog.Warn("the update was not told that this window stays", "error", err)
		}
	}
}

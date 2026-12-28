//go:build desktop

package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

const updateCheckEvery = 500 * time.Millisecond

// prepareInstallation repairs an update that a crash interrupted, when no daemon
// did it yet, and marks this copy as used by a window.
func prepareInstallation() updates.Installation {
	installation := updatesinfra.RunningInstallation()
	if _, err := updatesinfra.Recover(installation); err != nil {
		slog.Warn("leftovers of an update could not be cleaned", "error", err)
	}
	updatesinfra.HoldWindow(installation)
	return installation
}

// closeForUpdate closes the window when an update of this copy asks for it. The
// update opens it again. A request from before the start is not for this window.
func closeForUpdate(ctx context.Context, installation updates.Installation, quit func()) {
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
		if asked = area.WindowsMustClose(); asked && !before {
			quit()
			return
		}
	}
}

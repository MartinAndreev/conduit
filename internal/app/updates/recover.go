package updates

import (
	"errors"
	"log/slog"
	"path/filepath"

	domain "github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

// Recover ends an update that a crash interrupted, before anything opens the data.
// It returns only an error that the user must see: then the data is not complete,
// and no daemon may start. After restart the installed program has to run instead.
func Recover(r updatesinfra.Recoverer) (restart bool, err error) {
	recovery, err := r.Run()
	if errors.Is(err, updatesinfra.ErrNotRestored) {
		slog.Error("the old version is not back yet", "error", err)
		return false, err
	}
	if err != nil {
		slog.Warn("an interrupted update could not be cleaned up", "error", err)
	}
	if recovery.Interrupted {
		slog.Info("ended an interrupted update", "from", recovery.From, "to", recovery.To, "updated", recovery.Updated, "reason", recovery.Reason, "set_aside", recovery.SetAside)
	}
	if recovery.Interrupted && !recovery.Updated {
		leaveResult(recovery.DataDir, resultOf(recovery))
	}
	return recovery.Restart, nil
}

func resultOf(recovery updatesinfra.Recovery) result {
	note := result{Version: recovery.To, Problem: domain.ProblemInterrupted, Detail: recovery.Reason}
	if recovery.WentBack {
		note.Problem = domain.ProblemNotStarted
	}
	if recovery.SetAside != "" {
		note.Detail += "; the data of the new version is in " + filepath.Join(recovery.DataDir, recovery.SetAside)
	}
	return note
}

// leaveResult keeps the reason for the next daemon, which may be another version.
func leaveResult(dataDir string, note result) {
	if err := updatesinfra.WriteJSON(filepath.Join(dataDir, resultFile), note); err != nil {
		slog.Warn("the reason can't be kept for the user", "error", err)
	}
}

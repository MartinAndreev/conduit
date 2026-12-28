package updates

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

const (
	pollEvery = 200 * time.Millisecond

	defaultStopTimeout   = 60 * time.Second
	defaultWindowTimeout = 30 * time.Second
	defaultStartTimeout  = 90 * time.Second
)

// Helper ends an update after the daemon that prepared it stops. It runs as a
// process of its own, from a copy of the old program.
type Helper struct {
	Area updatesinfra.Area
	// Ready tells the daemon that the helper has taken over.
	Ready func()
	// TryTakeDaemon takes the lock of the data folder, so no daemon runs or can
	// start. It returns false while a daemon has it.
	TryTakeDaemon func(ctx context.Context, dataDir string) (release func() error, taken bool, err error)
	// DaemonVersion is the version of the daemon that answers, or "".
	DaemonVersion func(ctx context.Context, dataDir string) string
	OpenWindow    func(domain.Installation) error

	StopTimeout, WindowTimeout, StartTimeout time.Duration
}

// Run waits, swaps, starts the new version and goes back to the old one when the
// new one does not work.
func (h Helper) Run(ctx context.Context) error {
	h.setDefaults()
	locked, err := h.Area.Lock()
	if err != nil {
		return err
	}
	journal, err := locked.ReadJournal()
	if err != nil {
		locked.Unlock()
		return err
	}
	swapper := updatesinfra.Swapper{Area: h.Area, Journal: journal}
	if err := swapper.CheckStaged(); err != nil {
		locked.Unlock()
		return err
	}
	installation, dataDir := journal.Installation, journal.Daemon.DataDir
	reopen := updatesinfra.WindowOpen(installation)
	h.Ready()

	release, err := h.takeDaemon(ctx, dataDir, h.StopTimeout)
	if err != nil {
		// The old daemon still runs and nothing has changed.
		return errors.Join(err, locked.Discard())
	}
	err = h.closeWindows(ctx, installation)
	if err == nil {
		err = h.Area.SaveData(dataDir)
	}
	if err == nil {
		err = swapper.Swap()
	}
	if err := release(); err != nil {
		slog.Warn("the lock of the daemon was not released cleanly", "error", err)
	}
	if err == nil {
		err = h.startNew(ctx, swapper)
	}
	if err != nil {
		slog.Error("the update failed, the old version starts again", "from", journal.From, "to", journal.To, "error", err)
		h.startOld(ctx, journal, err)
	} else {
		slog.Info("the new version runs", "from", journal.From, "to", journal.To)
	}
	stayErr := h.Area.LetWindowsStay()
	if errors.Is(err, updatesinfra.ErrNotRestored) {
		// The next start repairs the installation with the files in the area.
		locked.Unlock()
	} else if err := locked.Discard(); err != nil {
		slog.Warn("leftovers of the update stay until the next start", "error", err)
	}
	if reopen {
		stayErr = errors.Join(stayErr, h.OpenWindow(installation))
	}
	return errors.Join(err, stayErr)
}

func (h *Helper) setDefaults() {
	if h.OpenWindow == nil {
		h.OpenWindow = updatesinfra.OpenWindow
	}
	for limit, usual := range map[*time.Duration]time.Duration{
		&h.StopTimeout: defaultStopTimeout, &h.WindowTimeout: defaultWindowTimeout, &h.StartTimeout: defaultStartTimeout,
	} {
		if *limit <= 0 {
			*limit = usual
		}
	}
}

// waitFor asks until the answer is yes or the time is over.
func waitFor(ctx context.Context, limit time.Duration, done func() (bool, error)) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		if yes, err := done(); yes || err != nil {
			return yes, err
		}
		select {
		case <-ctx.Done():
			return false, nil
		case <-time.After(pollEvery):
		}
	}
}

func (h Helper) takeDaemon(ctx context.Context, dataDir string, limit time.Duration) (func() error, error) {
	var release func() error
	taken, err := waitFor(ctx, limit, func() (bool, error) {
		var taken bool
		var err error
		release, taken, err = h.TryTakeDaemon(ctx, dataDir)
		return taken, err
	})
	if err == nil && !taken {
		err = errors.New("the daemon did not stop")
	}
	return release, err
}

func (h Helper) closeWindows(ctx context.Context, installation domain.Installation) error {
	if err := h.Area.AskWindowsToClose(); err != nil {
		return err
	}
	closed, err := waitFor(ctx, h.WindowTimeout, func() (bool, error) { return !updatesinfra.WindowOpen(installation), nil })
	if err == nil && !closed {
		err = &domain.Error{Problem: domain.ProblemWindowOpen, Detail: "a window of Conduit did not close"}
	}
	return err
}

// startNew leaves the new version running, or the old files and data in place.
func (h Helper) startNew(ctx context.Context, swapper updatesinfra.Swapper) error {
	journal := swapper.Journal
	process, err := updatesinfra.StartDaemon(journal.Installation, journal.Daemon)
	if err == nil {
		if h.waitForDaemon(ctx, journal.Daemon.DataDir, journal.To) {
			return nil
		}
		err = errors.Join(errors.New("the new version did not answer"), ignoreFinished(process.Kill()))
	}
	// Without the lock the old files still go back: a program that runs keeps its own.
	// The data waits for the lock, because two versions must not write it.
	release, lockErr := h.takeDaemon(ctx, journal.Daemon.DataDir, h.StopTimeout)
	if lockErr == nil {
		defer func() { _ = release() }()
		lockErr = h.Area.RestoreData(journal.Daemon.DataDir)
	}
	if lockErr != nil {
		slog.Error("the data stays as the new version left it", "error", lockErr)
	}
	return errors.Join(&domain.Error{Problem: domain.ProblemNotStarted, Detail: "the new version did not start", Err: err}, swapper.Undo())
}

func (h Helper) startOld(ctx context.Context, journal updatesinfra.Journal, cause error) {
	cause = updatesinfra.StepError(cause)
	dataDir := journal.Daemon.DataDir
	note := result{Version: journal.To, Problem: domain.ProblemOf(cause), Detail: cause.Error()}
	if err := updatesinfra.WriteJSON(filepath.Join(dataDir, resultFile), note); err != nil {
		slog.Warn("the reason can't be kept for the user", "error", err)
	}
	if _, err := updatesinfra.StartDaemon(journal.Installation, journal.Daemon); err != nil {
		slog.Error("the old version can't be started", "error", err)
		return
	}
	if !h.waitForDaemon(ctx, dataDir, journal.From) {
		slog.Error("the old version did not answer")
	}
}

func (h Helper) waitForDaemon(ctx context.Context, dataDir, version string) bool {
	runs, _ := waitFor(ctx, h.StartTimeout, func() (bool, error) { return h.DaemonVersion(ctx, dataDir) == version, nil })
	return runs
}

func ignoreFinished(err error) error {
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

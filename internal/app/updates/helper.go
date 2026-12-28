package updates

import (
	"context"
	"errors"
	"log/slog"
	"os"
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
	swapper := &updatesinfra.Swapper{Area: h.Area, Journal: journal}
	if err := swapper.CheckStaged(); err != nil {
		locked.Unlock()
		return err
	}
	installation := journal.Installation
	reopen := updatesinfra.WindowOpen(installation)
	h.Ready()

	release, err := h.takeDaemon(ctx, journal.Daemon.DataDir, h.StopTimeout)
	if err != nil {
		// The old daemon still runs and nothing has changed.
		return errors.Join(err, locked.DiscardLeftovers())
	}
	err = h.replaceFiles(ctx, swapper)
	if err := release(); err != nil {
		slog.Warn("the lock of the daemon was not released cleanly", "error", err)
	}
	if err == nil {
		err = h.startNew(ctx, swapper)
	}
	pending := h.Area.Pending()
	switch {
	case err == nil:
		slog.Info("the new version runs", "from", journal.From, "to", journal.To)
	case pending:
		// The old version must not start on this data. The next start of the daemon or
		// of the window goes on with the files in the area, and says what is wrong.
		slog.Error("the update failed and is not undone yet", "from", journal.From, "to", journal.To, "error", err)
	default:
		slog.Error("the update failed, the old version starts again", "from", journal.From, "to", journal.To, "error", err)
		h.startOld(ctx, journal, err)
	}
	stayErr := h.Area.LetWindowsStay()
	if pending {
		locked.Unlock()
	} else if err := locked.Discard(); err != nil {
		slog.Warn("leftovers of the update stay until the next start", "error", err)
	}
	// A window that refused to close shows the reason itself.
	if reopen && domain.ProblemOf(err) != domain.ProblemUnsavedFiles {
		stayErr = errors.Join(stayErr, h.OpenWindow(installation))
	}
	return errors.Join(err, stayErr)
}

// replaceFiles runs while no daemon can start. After an error the old files are in
// place, unless the area is pending.
func (h Helper) replaceFiles(ctx context.Context, swapper *updatesinfra.Swapper) error {
	if err := h.closeWindows(ctx, swapper.Journal.Installation); err != nil {
		return err
	}
	if err := swapper.SaveData(); err != nil {
		return err
	}
	if err := swapper.VerifyStaged(ctx); err != nil {
		return err
	}
	return swapper.Swap()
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
	closed, err := waitFor(ctx, h.WindowTimeout, func() (bool, error) {
		if h.Area.WindowStays() {
			return false, &domain.Error{Problem: domain.ProblemUnsavedFiles, Detail: "a window has files with unsaved changes"}
		}
		return !updatesinfra.WindowOpen(installation), nil
	})
	if err == nil && !closed {
		err = &domain.Error{Problem: domain.ProblemWindowOpen, Detail: "a window of Conduit did not close"}
	}
	return err
}

// startNew leaves the new version running, or the old files and data in place. The
// area is pending when it could do neither.
func (h Helper) startNew(ctx context.Context, swapper *updatesinfra.Swapper) error {
	journal := swapper.Journal
	process, err := updatesinfra.StartDaemon(journal.Installation, journal.Daemon)
	if err == nil {
		if h.newVersionCameUp(ctx, journal) {
			if err := h.Area.End(); err != nil {
				slog.Warn("the end of the update is not on the disk", "error", err)
			}
			return nil
		}
		err = errors.Join(errors.New("the new version did not answer"), ignoreFinished(process.Kill()))
	}
	notStarted := &domain.Error{Problem: domain.ProblemNotStarted, Detail: "the new version did not start", Err: err}
	release, err := h.takeDaemon(ctx, journal.Daemon.DataDir, h.StopTimeout)
	if err != nil {
		// Somebody still uses the data. It can be the new version, which came up after
		// all, so nothing goes back now, and the next start decides.
		return errors.Join(notStarted, err, swapper.MarkTried())
	}
	defer func() { _ = release() }()
	return errors.Join(notStarted, swapper.GoBack())
}

// newVersionCameUp also believes the mark of the daemon. A daemon that works but
// can't be reached from here may have new work already.
func (h Helper) newVersionCameUp(ctx context.Context, journal updatesinfra.Journal) bool {
	up, _ := waitFor(ctx, h.StartTimeout, func() (bool, error) {
		return h.DaemonVersion(ctx, journal.Daemon.DataDir) == journal.To || h.Area.NewVersionStarted(), nil
	})
	return up
}

func (h Helper) startOld(ctx context.Context, journal updatesinfra.Journal, cause error) {
	cause = updatesinfra.StepError(cause)
	dataDir := journal.Daemon.DataDir
	leaveResult(dataDir, result{Version: journal.To, Problem: domain.ProblemOf(cause), Detail: cause.Error()})
	if _, err := updatesinfra.StartDaemon(journal.Installation, journal.Daemon); err != nil {
		slog.Error("the old version can't be started", "error", err)
		return
	}
	runs, _ := waitFor(ctx, h.StartTimeout, func() (bool, error) { return h.DaemonVersion(ctx, dataDir) == journal.From, nil })
	if !runs {
		slog.Error("the old version did not answer")
	}
}

func ignoreFinished(err error) error {
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

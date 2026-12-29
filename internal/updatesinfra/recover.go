package updatesinfra

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

// Recovery is what a repair did.
type Recovery struct {
	// Interrupted is false when there was nothing to repair, or nothing yet.
	Interrupted bool
	Updated     bool
	// WentBack means that the new version was in place and did not come up.
	WentBack bool
	From, To string
	Reason   string
	// DataDir is the data folder of the interrupted update, and SetAside the folder
	// with the data of the new version, when it was kept.
	DataDir, SetAside string
	// Restart means that the installed program is not the one that runs any more.
	Restart bool
}

// Recoverer ends an update that a crash interrupted, so that the files and the
// data are of one version. It runs at the start of the daemon and of the window.
type Recoverer struct {
	Installation updates.Installation
	// Version is the one of the program that runs.
	Version string
	// DataDir is the data folder of a daemon that is about to open it, and empty
	// for a window.
	DataDir string
	// LockData takes the lock of a data folder. It returns false while a daemon has it.
	LockData func(dataDir string) (release func() error, taken bool, err error)

	hooks hooks
}

// Run does nothing while an update runs. An error with ErrNotRestored means that
// the data must not be opened.
func (r Recoverer) Run() (Recovery, error) {
	area := AreaOf(r.Installation)
	if r.Installation.Root == "" {
		return Recovery{}, nil
	}
	if _, err := os.Lstat(area.Dir); errors.Is(err, fs.ErrNotExist) {
		return Recovery{}, nil
	}
	locked, err := area.Lock()
	if updates.ProblemOf(err) == updates.ProblemBusy {
		return Recovery{}, r.whileBusy(area)
	}
	if err != nil {
		return Recovery{}, err
	}
	defer locked.Unlock()
	journal, err := area.ReadJournal()
	if errors.Is(err, fs.ErrNotExist) {
		return Recovery{}, locked.Discard()
	}
	if err != nil {
		return Recovery{}, fmt.Errorf("the journal of an update can't be read, so its files stay in %s: %w", area.Dir, err)
	}
	// The folder may have been moved since then.
	journal.Installation = r.Installation
	return r.repair(locked, &Swapper{Area: area, Journal: journal, hooks: r.hooks})
}

// whileBusy refuses data that is half restored. Whoever restores has the lock of
// the data, so a daemon that has it now came after a restore that failed.
func (r Recoverer) whileBusy(area Area) error {
	journal, err := area.ReadJournal()
	if err == nil && journal.Phase == rules.SwapRestoring && r.DataDir == journal.Daemon.DataDir {
		return fmt.Errorf("%w; another Conduit works on it, start again in a moment", ErrNotRestored)
	}
	return nil
}

func (r Recoverer) decide(s *Swapper) rules.RecoveryDecision {
	return rules.DecideRecovery(rules.RecoveryFacts{
		Phase: s.Journal.Phase, Files: s.files(), Started: s.Area.NewVersionStarted(), Tried: s.Journal.Tried,
		DaemonStarts: r.DataDir != "" && r.DataDir == s.Journal.Daemon.DataDir,
	})
}

func (r Recoverer) repair(locked *LockedArea, s *Swapper) (Recovery, error) {
	decision := r.decide(s)
	done := Recovery{Interrupted: true, From: s.Journal.From, To: s.Journal.To, DataDir: s.Journal.Daemon.DataDir}
	if decision.Kind == rules.RecoveryFinish {
		if err := s.finish(); err != nil {
			return Recovery{}, err
		}
		if r.mustRestart(s, done.To) {
			// The new program decides about its own start.
			return Recovery{Restart: true}, nil
		}
		decision = r.decide(s)
	}
	done.Updated, done.Reason = decision.Updated, decision.Reason
	switch decision.Kind {
	case rules.RecoveryDiscard:
		return done, locked.Discard()
	case rules.RecoveryUndo:
		if err := s.Undo(); err != nil {
			return Recovery{}, err
		}
		done.Restart = r.mustRestart(s, done.From)
		return done, locked.Discard()
	case rules.RecoveryTry:
		return Recovery{}, s.MarkTried()
	case rules.RecoveryGoBack:
		return r.goBack(locked, s, done)
	}
	return Recovery{}, nil
}

func (r Recoverer) mustRestart(s *Swapper, installed string) bool {
	return s.changed && r.Version != installed
}

func (r Recoverer) goBack(locked *LockedArea, s *Swapper, done Recovery) (Recovery, error) {
	release, taken, err := r.LockData(done.DataDir)
	if err != nil {
		return Recovery{}, r.notRestored(done, fmt.Errorf("%w: %w", ErrNotRestored, err))
	}
	if !taken {
		// A daemon works with the data, so this is not the time.
		return Recovery{}, nil
	}
	defer func() { _ = release() }()
	if s.Journal.Phase != rules.SwapRestoring {
		// The new version did not come up, but a command of it can have written to
		// the data since the update. Nobody asked for that to go away.
		s.Journal.SetAside = "update-" + done.To + "-" + time.Now().Format("20060102-150405")
	}
	if err := s.GoBack(); err != nil {
		return Recovery{}, r.notRestored(done, err)
	}
	done.WentBack, done.SetAside = true, s.Journal.SetAside
	done.Restart = r.mustRestart(s, done.From)
	return done, locked.Discard()
}

// notRestored stops only a daemon of the same data, and warns a window.
func (r Recoverer) notRestored(done Recovery, err error) error {
	if r.DataDir != "" && r.DataDir != done.DataDir {
		return fmt.Errorf("the data in %s: %v", done.DataDir, err)
	}
	return err
}

// finish puts the remaining new files in place, or all old ones.
func (s *Swapper) finish() error {
	err := s.replaceAll()
	if err == nil {
		err = s.enter(rules.SwapReplaced)
	}
	if err != nil {
		return errors.Join(err, s.Undo())
	}
	return nil
}

// ConfirmStart ends an update after the daemon came up with the data. From now on
// the data can have new work, so there is no way back any more.
func ConfirmStart(i updates.Installation, dataDir string) error {
	if i.Root == "" {
		return nil
	}
	area := AreaOf(i)
	if !area.waitsForStart(dataDir) {
		return nil
	}
	marked := area.markStarted()
	if errors.Is(marked, fs.ErrNotExist) {
		return nil // The helper has just ended the update.
	}
	locked, err := area.Lock()
	if updates.ProblemOf(err) == updates.ProblemBusy {
		// The helper waits for this daemon and ends the update.
		return marked
	}
	if err != nil {
		return errors.Join(marked, err)
	}
	if !area.waitsForStart(dataDir) {
		locked.Unlock()
		return marked
	}
	return locked.Discard()
}

func (a Area) waitsForStart(dataDir string) bool {
	journal, err := a.ReadJournal()
	return err == nil && journal.Phase == rules.SwapReplaced && journal.Daemon.DataDir == dataDir
}

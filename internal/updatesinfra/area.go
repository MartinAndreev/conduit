package updatesinfra

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

const (
	areaLockFile    = "lock"
	areaJournalFile = "journal.json"
	areaCloseFile   = "close-windows"
	areaStayFile    = "window-stays"
	areaStartedFile = "started"
	areaSpareFile   = "spare"
	areaPackageFile = "package"
	areaNewFolder   = "new"
	areaOldFolder   = "old"
	areaAsideFolder = "aside"
	areaToolFolder  = "helper"
)

// Area is the private folder of an update. It is beside the files that change,
// so every move is one rename on the same disk, and both programs of an
// installation find it without knowing anything else.
type Area struct{ Dir string }

func AreaOf(i updates.Installation) Area {
	if i.Kind == updates.InstallMacApp {
		return Area{Dir: filepath.Join(filepath.Dir(i.Root), "."+filepath.Base(i.Root)+".update")}
	}
	return Area{Dir: filepath.Join(i.Root, ".conduit-update")}
}

func (a Area) path(parts ...string) string {
	return filepath.Join(append([]string{a.Dir}, parts...)...)
}

// LockedArea is an Area that no other process changes now.
type LockedArea struct {
	Area
	lock *os.File
}

// Lock creates the area if needed. Another process that has it is ProblemBusy.
func (a Area) Lock() (*LockedArea, error) {
	busy := &updates.Error{Problem: updates.ProblemBusy, Detail: "another Conduit is updating this copy"}
	for range 3 {
		if err := os.Mkdir(a.Dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, err := os.Lstat(a.Dir); err != nil || !info.IsDir() {
			return nil, errors.Join(fmt.Errorf("%s is not a folder", a.Dir), err)
		}
		lock, err := os.OpenFile(a.path(areaLockFile), os.O_CREATE|os.O_RDWR, 0o600)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		locked, err := tryLock(lock, true)
		if err != nil || !locked {
			_ = lock.Close()
			if err == nil {
				err = busy
			}
			return nil, err
		}
		// The one before may have deleted the file after it was opened here.
		mine, errMine := lock.Stat()
		current, errCurrent := os.Stat(a.path(areaLockFile))
		if errMine == nil && errCurrent == nil && os.SameFile(mine, current) {
			return &LockedArea{Area: a, lock: lock}, nil
		}
		_ = lock.Close()
	}
	return nil, busy
}

// Unlock lets another process continue with the files in the area.
func (a *LockedArea) Unlock() { _ = a.lock.Close() }

// Discard deletes the area. A program that still runs from it stays on Windows
// and goes away at the next start.
func (a *LockedArea) Discard() error {
	// The journal goes first: a half of the area must not look like an update.
	if err := a.End(); err != nil {
		a.Unlock()
		return err
	}
	entries, err := os.ReadDir(a.Dir)
	errs := []error{err}
	for _, entry := range entries {
		if entry.Name() != areaLockFile {
			errs = append(errs, os.RemoveAll(a.path(entry.Name())))
		}
	}
	if runtime.GOOS == "windows" {
		a.Unlock()
	} else {
		defer a.Unlock()
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return errors.Join(os.Remove(a.path(areaLockFile)), os.Remove(a.Dir))
}

// DiscardLeftovers deletes the area unless a repair still needs it.
func (a *LockedArea) DiscardLeftovers() error {
	if a.Pending() {
		a.Unlock()
		return &updates.Error{Problem: updates.ProblemBusy, Detail: "an earlier update has not ended, and its files are still needed: " + a.Dir}
	}
	return a.Discard()
}

// Pending reports whether an update in the area still has to go on or back. A
// journal that can't be read counts as one.
func (a Area) Pending() bool {
	journal, err := a.ReadJournal()
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return rules.DecideLeftovers(true, journal.Phase).Kind == rules.LeftoversNeeded
}

// End makes the result of the update final. Without the journal everything else
// in the area is a leftover. It also works on a full disk.
func (a Area) End() error {
	if err := removeIfThere(a.path(areaJournalFile)); err != nil {
		return err
	}
	syncDir(a.Dir)
	return nil
}

// DaemonStart is how the daemon was started, to start it the same way again.
type DaemonStart struct {
	Args    []string `json:"args"`
	WorkDir string   `json:"work_dir"`
	DataDir string   `json:"data_dir"`
}

// SwapFile is one thing that is replaced: a file in the folder, or the app.
type SwapFile struct {
	// Name is relative to the installation; "." is all of it.
	Name string `json:"name"`
	// OldSHA256 is empty when there was no such file.
	OldSHA256 string `json:"old_sha256"`
	NewSHA256 string `json:"new_sha256"`
}

// Journal has everything that the helper needs, and that a repair needs after a crash.
type Journal struct {
	Installation updates.Installation `json:"installation"`
	From         string               `json:"from"`
	To           string               `json:"to"`
	// Staged is the folder with the new files, or the new app, inside the area.
	Staged string      `json:"staged"`
	Files  []SwapFile  `json:"files"`
	Daemon DaemonStart `json:"daemon"`
	// Phase is on the disk before the first change that it allows.
	Phase rules.SwapPhase `json:"phase"`
	// Data has every file of the data folder that goes back with the old version.
	Data []DataFile `json:"data,omitempty"`
	// Tried means that the new version was started and did not come up.
	Tried bool `json:"tried,omitempty"`
	// SetAside is a folder in the data folder for the files of the new version
	// when the old ones go back. Without it they are deleted.
	SetAside string `json:"set_aside,omitempty"`
}

// DataFile is a file of the data folder. The copy is in the area when it existed.
type DataFile struct {
	Name    string `json:"name"`
	Existed bool   `json:"existed"`
}

func (a Area) WriteJournal(j Journal) error {
	return WriteJSON(a.path(areaJournalFile), j)
}

func (a Area) ReadJournal() (Journal, error) {
	var j Journal
	raw, err := os.ReadFile(a.path(areaJournalFile))
	if err == nil {
		err = json.Unmarshal(raw, &j)
	}
	return j, err
}

// AskWindowsToClose tells the windows of this copy to close.
func (a Area) AskWindowsToClose() error {
	if err := removeIfThere(a.path(areaStayFile)); err != nil {
		return err
	}
	return os.WriteFile(a.path(areaCloseFile), nil, 0o600)
}

// LetWindowsStay takes the request back, before a window opens again.
func (a Area) LetWindowsStay() error {
	return removeIfThere(a.path(areaCloseFile))
}

// WindowsMustClose is what a window asks from time to time.
func (a Area) WindowsMustClose() bool {
	_, err := os.Lstat(a.path(areaCloseFile))
	return err == nil
}

// KeepWindow is the answer of a window that has unsaved work and does not close.
func (a Area) KeepWindow() error {
	return os.WriteFile(a.path(areaStayFile), nil, 0o600)
}

// WindowStays reports whether a window refused to close.
func (a Area) WindowStays() bool {
	_, err := os.Lstat(a.path(areaStayFile))
	return err == nil
}

// NewVersionStarted reports whether the new version came up at least once.
func (a Area) NewVersionStarted() bool {
	_, err := os.Lstat(a.path(areaStartedFile))
	return err == nil
}

func (a Area) markStarted() error {
	file, err := os.OpenFile(a.path(areaStartedFile), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = errors.Join(flush(file), file.Close())
	syncDir(a.Dir)
	return err
}

func removeIfThere(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// flush waits until a file is on the disk. Tests that crash hundreds of times skip it.
var flush = (*os.File).Sync

// syncDir makes new names in a folder survive a power cut. Not every system can
// do it, and there is nothing to do about that.
func syncDir(dir string) {
	if folder, err := os.Open(dir); err == nil {
		_ = flush(folder)
		_ = folder.Close()
	}
}

// WriteJSON replaces a file as a whole and waits until it is on the disk.
func WriteJSON(path string, value any) (err error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	_, err = file.Write(raw)
	if err = errors.Join(err, flush(file), file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err == nil {
		syncDir(filepath.Dir(path))
	}
	return err
}

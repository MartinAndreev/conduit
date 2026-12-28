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
)

const (
	areaLockFile    = "lock"
	areaJournalFile = "journal.json"
	areaCloseFile   = "close-windows"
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
	// Swapping is set right before the first installed file changes.
	Swapping bool `json:"swapping"`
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
	return os.WriteFile(a.path(areaCloseFile), nil, 0o600)
}

// LetWindowsStay takes the request back, before a window opens again.
func (a Area) LetWindowsStay() error {
	if err := os.Remove(a.path(areaCloseFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// WindowsMustClose is what a window asks from time to time.
func (a Area) WindowsMustClose() bool {
	_, err := os.Lstat(a.path(areaCloseFile))
	return err == nil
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
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

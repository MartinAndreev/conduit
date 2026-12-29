package pluginsinfra

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	installAreaName = ".installer"
	stagingPrefix   = "new-"
	trashPrefix     = "trash-"
	previousFolder  = "previous"
	waitingFolder   = "waiting"
)

// InstallArea is the private folder of the installer. It is in the plugins
// folder, so moving a plugin in or out is one rename on the same disk, and it
// has no plugin.json, so a scan passes over it.
type InstallArea struct{ PluginsDir string }

func (a InstallArea) path(parts ...string) string {
	return filepath.Join(append([]string{a.PluginsDir, installAreaName}, parts...)...)
}

// WorkDir is for temporary files. Recover empties it.
func (a InstallArea) WorkDir() string { return a.path() }

// NewStaging creates an empty folder for a plugin that is not installed yet.
func (a InstallArea) NewStaging() (string, error) {
	if err := os.MkdirAll(a.path(), 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(a.path(), stagingPrefix+"*")
}

// Installed is the folder of an installed plugin.
func (a InstallArea) Installed(name string) string { return filepath.Join(a.PluginsDir, name) }

// Waiting is the folder of an update that waits for approval.
func (a InstallArea) Waiting(name string) string { return a.path(waitingFolder, name) }

// Place puts a new plugin in the plugins folder.
func (a InstallArea) Place(staged, name string) error {
	target := a.Installed(name)
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("%s is already there", target), err)
	}
	return os.Rename(staged, target)
}

// KeepWaiting puts an update beside the installed version, instead of an older one.
func (a InstallArea) KeepWaiting(staged, name string) error {
	if err := os.MkdirAll(a.path(waitingFolder), 0o700); err != nil {
		return err
	}
	if err := a.DropWaiting(name); err != nil {
		return err
	}
	return os.Rename(staged, a.Waiting(name))
}

func (a InstallArea) DropWaiting(name string) error { return os.RemoveAll(a.Waiting(name)) }

// Replacement is a new version in place of the installed one, which is still
// kept. It ends with Keep or Undo; Recover ends one that a crash left.
type Replacement struct {
	target   string
	previous string
	area     InstallArea
}

// Replace swaps the installed version for the staged one. After a failure the
// installed version is where it was.
func (a InstallArea) Replace(staged, name string) (Replacement, error) {
	swap := Replacement{target: a.Installed(name), previous: a.path(previousFolder, name), area: a}
	if err := os.MkdirAll(a.path(previousFolder), 0o700); err != nil {
		return swap, err
	}
	if err := os.RemoveAll(swap.previous); err != nil {
		return swap, err
	}
	if err := os.Rename(swap.target, swap.previous); err != nil {
		return swap, err
	}
	if err := os.Rename(staged, swap.target); err != nil {
		return swap, errors.Join(err, os.Rename(swap.previous, swap.target))
	}
	return swap, nil
}

// Keep removes the version before.
func (r Replacement) Keep() { _ = os.RemoveAll(r.previous) }

// Undo puts the version before back.
func (r Replacement) Undo() error {
	return errors.Join(r.area.discard(r.target), os.Rename(r.previous, r.target))
}

// Remove takes a plugin out of the plugins folder with one rename, so no scan
// sees a half of it, and then deletes the files.
func (a InstallArea) Remove(dir string) error {
	if filepath.Dir(dir) != filepath.Clean(a.PluginsDir) {
		return fmt.Errorf("%s is not in the plugins folder", dir)
	}
	return a.discard(dir)
}

func (a InstallArea) discard(dir string) error {
	if err := os.MkdirAll(a.path(), 0o700); err != nil {
		return err
	}
	trash, err := os.MkdirTemp(a.path(), trashPrefix+"*")
	if err != nil {
		return err
	}
	if err := os.Rename(dir, filepath.Join(trash, "plugin")); err != nil {
		return errors.Join(err, os.Remove(trash))
	}
	_ = os.RemoveAll(trash)
	return nil
}

// Recover finishes what a crash interrupted: it puts back a version that was
// moved away before the new one was in place, and deletes the leftovers. Call
// it before the first scan.
func (a InstallArea) Recover() error {
	var errs []error
	previous, err := os.ReadDir(a.path(previousFolder))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, entry := range previous {
		kept, target := a.path(previousFolder, entry.Name()), a.Installed(entry.Name())
		if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, os.Rename(kept, target))
			continue
		}
		errs = append(errs, os.RemoveAll(kept))
	}
	leftovers, err := os.ReadDir(a.path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, entry := range leftovers {
		if strings.HasPrefix(entry.Name(), stagingPrefix) || strings.HasPrefix(entry.Name(), trashPrefix) {
			errs = append(errs, os.RemoveAll(a.path(entry.Name())))
		}
	}
	return errors.Join(errs...)
}

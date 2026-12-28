package updatesinfra

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/MartinAndreev/conduit/internal/updates/rules"
)

const (
	areaDataFolder = "data"
	spareBytes     = 64 << 10
)

// ErrNotRestored means that the old version is not back with all of its data. No
// daemon may open the data. The area stays, and the next start goes on.
var ErrNotRestored = errors.New("the last update failed, and your previous data is not back in place yet")

// dataFiles are the files of the data folder that a new version may bring to a
// format that the old one refuses to read. A log of a database is before its
// database, see restoreData.
var dataFiles = []string{
	"conduit.db-wal", "conduit.db",
	"catalog.db-wal", "catalog.db",
	"config.yaml", "bot-mappings.yaml", "plugins-state.json", "project-settings.json",
}

// sharedMemoryFiles belong to one set of database files. The engine makes them again.
var sharedMemoryFiles = []string{"conduit.db-shm", "conduit.db-tshm", "catalog.db-shm", "catalog.db-tshm"}

// SaveData keeps a copy of the data that a new version may convert. No daemon may
// run meanwhile.
func (s *Swapper) SaveData() error {
	folder := s.Area.path(areaDataFolder)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	saved := make([]DataFile, 0, len(dataFiles))
	for _, name := range dataFiles {
		err := s.before("save " + name)
		if err == nil {
			err = copyFile(filepath.Join(s.Journal.Daemon.DataDir, name), filepath.Join(folder, name))
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("keep %s: %w", name, err)
		}
		saved = append(saved, DataFile{Name: name, Existed: err == nil})
	}
	syncDir(folder)
	s.Journal.Data = saved
	return s.writeSpare()
}

// writeSpare reserves space for the journal. Random bytes, because some disks
// don't store zeros.
func (s *Swapper) writeSpare() error {
	spare := make([]byte, spareBytes)
	_, _ = rand.Read(spare)
	return os.WriteFile(s.Area.path(areaSpareFile), spare, 0o600)
}

// GoBack puts the old files and the old data in place. The caller has the lock of
// the data folder. After an error the area has all that is needed to go on, also
// for another process after a crash.
func (s *Swapper) GoBack() error {
	var err error
	if s.Journal.Phase != rules.SwapRestoring {
		err = s.enter(rules.SwapRestoring)
	}
	// The old program comes first: if this ends in the middle, the next start is
	// with the version that is known to work, and it goes on here.
	if err == nil {
		err = s.Undo()
	}
	if err == nil {
		err = s.restoreData()
	}
	if err == nil {
		// Before anybody can use the old data again. Another round would undo that work.
		err = s.Area.End()
	}
	if err != nil {
		return fmt.Errorf("%w; a copy is safe in %s: %w", ErrNotRestored, s.Area.Dir, StepError(err))
	}
	return nil
}

// restoreData can stop at any step and run again. A copy leaves the area only when
// it is in place, so a copy that is still there is work that is left. All files of
// the new version go first, which also frees their space. A database comes back
// after its log, so there is never a database beside the log of another one, and a
// half of the work is no database at all instead of an old one that looks complete.
func (s *Swapper) restoreData() error {
	dataDir := s.Journal.Daemon.DataDir
	for _, name := range sharedMemoryFiles {
		if err := removeIfThere(filepath.Join(dataDir, name)); err != nil {
			return err
		}
	}
	var waiting []DataFile
	for _, file := range s.Journal.Data {
		if file.Existed {
			if _, err := os.Lstat(s.savedData(file)); errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			waiting = append(waiting, file)
		}
		if err := s.clearNewData(file.Name); err != nil {
			return fmt.Errorf("move %s of the new version away: %w", file.Name, err)
		}
	}
	syncDir(dataDir)
	for _, file := range waiting {
		err := s.before("restore " + file.Name)
		if err == nil {
			err = s.moveData(s.savedData(file), filepath.Join(dataDir, file.Name))
		}
		if err != nil {
			return fmt.Errorf("put back %s: %w", file.Name, err)
		}
		syncDir(dataDir)
	}
	return nil
}

func (s Swapper) savedData(file DataFile) string { return s.Area.path(areaDataFolder, file.Name) }

func (s Swapper) clearNewData(name string) error {
	if err := s.before("clear " + name); err != nil {
		return err
	}
	current := filepath.Join(s.Journal.Daemon.DataDir, name)
	if s.Journal.SetAside == "" {
		return removeIfThere(current)
	}
	folder := filepath.Join(s.Journal.Daemon.DataDir, s.Journal.SetAside)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	aside := filepath.Join(folder, name)
	if _, err := os.Lstat(aside); err == nil {
		// The new one is safe already, and this is a part of an interrupted restore.
		return removeIfThere(current)
	}
	if err := os.Rename(current, aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// moveData copies only when the area is on another disk than the data.
func (s Swapper) moveData(source, target string) error {
	rename := os.Rename
	if s.hooks.rename != nil {
		rename = s.hooks.rename
	}
	if rename(source, target) == nil {
		return nil
	}
	part := target + ".restore"
	err := copyFile(source, part)
	if err == nil {
		err = s.before("place " + filepath.Base(target))
	}
	if err == nil {
		err = os.Rename(part, target)
	}
	if err != nil {
		return errors.Join(err, removeIfThere(part))
	}
	syncDir(filepath.Dir(target))
	if err := s.before("copied " + filepath.Base(target)); err != nil {
		return err
	}
	return os.Remove(source)
}

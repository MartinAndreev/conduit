package updatesinfra

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const areaDataFolder = "data"

// dataFiles are the files of the data folder that a new version may bring to a
// format that the old one refuses to read.
var dataFiles = []string{"conduit.db", "conduit.db-wal", "config.yaml"}

// SaveData keeps a copy of the data that a new version may convert. No daemon may
// run meanwhile.
func (a Area) SaveData(dataDir string) error {
	if err := os.MkdirAll(a.path(areaDataFolder), 0o700); err != nil {
		return err
	}
	for _, name := range dataFiles {
		err := copyFile(filepath.Join(dataDir, name), a.path(areaDataFolder, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("keep %s: %w", name, err)
		}
	}
	return nil
}

// RestoreData puts the data back as SaveData found it, for the old version.
func (a Area) RestoreData(dataDir string) error {
	var errs []error
	for _, name := range dataFiles {
		target := filepath.Join(dataDir, name)
		restored := target + ".restore"
		err := copyFile(a.path(areaDataFolder, name), restored)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// The new version made the file.
			if err = os.Remove(target); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		case err == nil:
			err = os.Rename(restored, target)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("put back %s: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

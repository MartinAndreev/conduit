//go:build windows

package updatesinfra

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/MartinAndreev/conduit/internal/updates"
)

const (
	runningMutex = "ConduitIsRunning"
	// installedKey is where the installer describes Conduit for the list of apps.
	installedKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{6C1B7B0E-6E0C-4D53-9C53-3B5F0B0D7A41}_is1`
)

// MarkRunning keeps the installer from changing the programs while this process
// lives. Both names are in scripts/windows/installer.iss too.
func MarkRunning() {
	name, err := windows.UTF16PtrFromString(runningMutex)
	if err == nil {
		// Windows closes it with the process.
		_, _ = windows.CreateMutex(nil, false, name)
	}
}

// NoteInstalledVersion corrects the version in the list of apps after an update
// from inside Conduit. A copy without the installer has nothing to correct.
func NoteInstalledVersion(i updates.Installation, version string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, installedKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	folder, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !strings.EqualFold(filepath.Clean(folder), i.Root) {
		return err
	}
	return key.SetStringValue("DisplayVersion", version)
}

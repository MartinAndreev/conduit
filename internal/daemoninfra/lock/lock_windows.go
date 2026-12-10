//go:build windows

package lock

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/MartinAndreev/conduit/internal/daemon"
	"golang.org/x/sys/windows"
)

func openLockFileNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

func acquireOSLock(file *os.File) error {
	var overlapped windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(file.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&overlapped,
	)
	if err == nil {
		return nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return daemon.ErrAlreadyRunning
	}
	return fmt.Errorf("acquire Windows lock on daemon lock: %w", err)
}

func releaseOSLock(file *os.File) error {
	var overlapped windows.Overlapped
	if err := windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped); err != nil {
		return fmt.Errorf("release Windows lock on daemon lock: %w", err)
	}
	return nil
}

func enforcePrivateFileMode(*os.File) error { return nil }

func enforcePrivateDirMode(string) error { return nil }

// Windows cannot portably sync a directory using os.File.Sync.
func syncDirectory(string) error { return nil }

func isSocketMode(fs.FileMode) bool { return false }

func supportsUnixSocket() bool { return false }

func maxUnixSocketPathLen() int { return 0 }

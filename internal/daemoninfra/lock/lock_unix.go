//go:build !windows

package lock

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/MartinAndreev/conduit/internal/daemon"
	"golang.org/x/sys/unix"
)

func openLockFileNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0o600)
}

func acquireOSLock(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return daemon.ErrAlreadyRunning
	}
	return fmt.Errorf("acquire flock on daemon lock: %w", err)
}

func releaseOSLock(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_UN); err != nil {
		return fmt.Errorf("release flock on daemon lock: %w", err)
	}
	return nil
}

func enforcePrivateFileMode(file *os.File) error {
	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("chmod private daemon file: %w", err)
	}
	return nil
}

func enforcePrivateDirMode(path string) error {
	if err := os.Chmod(path, 0o700); err != nil {
		return fmt.Errorf("chmod daemon data directory: %w", err)
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func isSocketMode(mode fs.FileMode) bool {
	return mode&os.ModeSocket != 0
}

func supportsUnixSocket() bool {
	return true
}

func maxUnixSocketPathLen() int {
	return len(unix.RawSockaddrUnix{}.Path) - 1
}

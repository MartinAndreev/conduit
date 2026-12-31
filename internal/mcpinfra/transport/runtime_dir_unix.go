//go:build !windows

package transport

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const openNoFollow = unix.O_NOFOLLOW

func runtimeBaseName(dataDirHash string) string {
	return fmt.Sprintf("cnd-%d-%s", os.Getuid(), dataDirHash)
}

func runtimeTempDirs() []string {
	return []string{os.TempDir(), "/tmp"}
}

func maxUnixSocketPathLen() int {
	return len(unix.RawSockaddrUnix{}.Path) - 1
}

func openLockFile(path string, create bool) (*os.File, error) {
	flags := os.O_RDWR | unix.O_NOFOLLOW
	if create {
		flags |= os.O_CREATE
	}
	return os.OpenFile(path, flags, 0o600)
}

func tryLockFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func unlockFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_UN)
}

func ownedByCurrentUser(_ string, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Getuid())
}

func makePrivate(dir string) error {
	return os.Chmod(dir, 0o700)
}

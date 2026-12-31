//go:build windows

package transport

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// Windows has the same Unix domain sockets as the other systems since Windows
// 10 1803, so the runtime folder is shared with them. Only its privacy differs:
// a folder is private through its access list and not through its mode.

// openNoFollow is empty: the session folder is private, so nobody else can put a
// link in it.
const openNoFollow = 0

// maxWindowsSocketPath is sun_path of 108 bytes without the closing zero.
const maxWindowsSocketPath = 107

func runtimeBaseName(dataDirHash string) string {
	return "cnd-" + dataDirHash
}

func runtimeTempDirs() []string {
	// The temporary folder is already the user's own. The cache folder is a few
	// characters shorter, for a long user name.
	dirs := []string{os.TempDir()}
	if cache, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, cache)
	}
	return dirs
}

func maxUnixSocketPathLen() int {
	return maxWindowsSocketPath
}

// openLockFile lets the file be deleted while it is open, as on Unix. Otherwise
// a folder could not be removed while its lock is held.
func openLockFile(path string, create bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	disposition := uint32(windows.OPEN_EXISTING)
	if create {
		disposition = windows.OPEN_ALWAYS
	}
	handle, err := windows.CreateFile(
		name,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		disposition,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}

func tryLockFile(f *os.File) error {
	return windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, new(windows.Overlapped),
	)
}

func unlockFile(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}

// ownedByCurrentUser also accepts the Administrators group: it owns what a
// program started as administrator creates, and no other user can create such a
// folder.
func ownedByCurrentUser(path string, _ os.FileInfo) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	user, err := currentUserSID()
	if err != nil {
		return false
	}
	return owner.Equals(user) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid)
}

// makePrivate leaves the folder and all that is created in it to this user and
// the system, and stops the access that comes from the folder above.
func makePrivate(dir string) error {
	user, err := currentUserSID()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.String() + ")(A;OICI;FA;;;SY)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if dacl == nil {
		return errors.New("the access list is empty")
	}
	return windows.SetNamedSecurityInfo(
		dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil,
	)
}

func currentUserSID() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

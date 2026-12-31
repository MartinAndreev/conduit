//go:build windows

package transport

import (
	"errors"
	"fmt"
	"net"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// sioAFUnixGetPeerPID is SIO_AF_UNIX_GETPEERPID from afunix.h.
const sioAFUnixGetPeerPID = 0x58000100

// PeerIdentity asks Windows for the process at the other end of conn and checks
// whether it belongs to the current user. Windows has no numeric user ID and
// os.Getuid is always -1, so UID has that value for the current user and 0 for
// anybody else.
func PeerIdentity(conn net.Conn) (PeerCredentials, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerCredentials{}, fmt.Errorf("%w: expected unix domain socket connection", ErrPeerVerificationFailed)
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return PeerCredentials{}, fmt.Errorf("%w: %v", ErrPeerVerificationFailed, err)
	}
	var pid, returned uint32
	var pidErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		pidErr = windows.WSAIoctl(
			windows.Handle(fd), sioAFUnixGetPeerPID,
			nil, 0,
			(*byte)(unsafe.Pointer(&pid)), uint32(unsafe.Sizeof(pid)),
			&returned, nil, 0,
		)
	})
	if err := errors.Join(ctrlErr, pidErr); err != nil {
		return PeerCredentials{}, fmt.Errorf("%w: SIO_AF_UNIX_GETPEERPID: %v", ErrPeerVerificationFailed, err)
	}
	if pid == 0 {
		return PeerCredentials{}, fmt.Errorf("%w: the process at the other end is unknown", ErrPeerVerificationFailed)
	}
	creds := PeerCredentials{PIDVerified: true, PID: int(pid)}
	same, err := belongsToCurrentUser(pid)
	if err != nil {
		return creds, fmt.Errorf("%w: user of process %d: %v", ErrPeerVerificationFailed, pid, err)
	}
	creds.UIDVerified = true
	if same {
		creds.UID = uint32(os.Getuid())
	}
	return creds, nil
}

func belongsToCurrentUser(pid uint32) (bool, error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return false, err
	}
	defer token.Close()
	peer, err := token.GetTokenUser()
	if err != nil {
		return false, err
	}
	user, err := currentUserSID()
	if err != nil {
		return false, err
	}
	return peer.User.Sid.Equals(user), nil
}

// ProcessStartTime returns when pid was started, in units of 100 nanoseconds. It
// tells a process from a later one that got the same number.
func ProcessStartTime(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(process)
	// A process that has ended stays known while somebody holds a handle to it.
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
		return 0, false
	}
	return int64(created.HighDateTime)<<32 | int64(created.LowDateTime), true
}

// IsDescendantOf reports whether pid is ancestorPID or was started by it,
// directly or through other processes. Windows does not clear the number of a
// parent that has ended, so a parent must be older than its child.
func IsDescendantOf(pid, ancestorPID int, expectedAncestorStart int64) bool {
	if pid <= 0 || ancestorPID <= 0 {
		return false
	}
	parents, err := parentProcesses()
	if err != nil {
		return false
	}
	cur := pid
	var childStart int64
	hasChildStart := false
	for depth := 0; depth < 32; depth++ {
		curStart, ok := ProcessStartTime(cur)
		if !ok || (hasChildStart && childStart < curStart) {
			return false
		}
		if cur == ancestorPID {
			return expectedAncestorStart <= 0 || curStart == expectedAncestorStart
		}
		parent, ok := parents[cur]
		if !ok || parent <= 0 || parent == cur {
			return false
		}
		childStart, hasChildStart = curStart, true
		cur = parent
	}
	return false
}

func parentProcesses() (map[int]int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	parents := make(map[int]int)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		parents[int(entry.ProcessID)] = int(entry.ParentProcessID)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return parents, nil
}

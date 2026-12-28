//go:build darwin

package transport

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// PeerIdentity queries the macOS kernel for both the effective UID
// (LOCAL_PEERCRED) and PID (LOCAL_PEERPID) of the peer connected to conn.
func PeerIdentity(conn net.Conn) (PeerCredentials, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerCredentials{}, fmt.Errorf("%w: expected unix domain socket connection", ErrPeerVerificationFailed)
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return PeerCredentials{}, fmt.Errorf("%w: %v", ErrPeerVerificationFailed, err)
	}
	var creds PeerCredentials
	var uidErr, pidErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		xucred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if err != nil {
			uidErr = err
		} else {
			creds.UIDVerified = true
			creds.UID = xucred.Uid
		}
		pid, err := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		if err != nil {
			pidErr = err
		} else if pid > 0 {
			creds.PIDVerified = true
			creds.PID = pid
		}
	})
	if ctrlErr != nil {
		return PeerCredentials{}, fmt.Errorf("%w: %v", ErrPeerVerificationFailed, ctrlErr)
	}
	if uidErr != nil {
		return creds, fmt.Errorf("%w: LOCAL_PEERCRED: %v", ErrPeerVerificationFailed, uidErr)
	}
	if pidErr != nil {
		return creds, fmt.Errorf("%w: LOCAL_PEERPID: %v", ErrPeerVerificationFailed, pidErr)
	}
	return creds, nil
}

// ProcessStartTime returns the kernel-recorded start timestamp (microseconds
// since epoch) for pid, used to detect PID reuse across sessions.
func ProcessStartTime(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, false
	}
	st := kp.Proc.P_starttime
	return int64(st.Sec)*1_000_000 + int64(st.Usec), true
}

// IsDescendantOf reports whether pid equals ancestorPID or descends from
// ancestorPID according to macOS kernel process parent links AND verifies that
// each child's start time is >= its parent's start time and (when
// expectedAncestorStart > 0) that ancestorPID's start time matches, closing
// PID-reuse spoofing.
func IsDescendantOf(pid, ancestorPID int, expectedAncestorStart int64) bool {
	if pid <= 0 || ancestorPID <= 0 {
		return false
	}
	cur := pid
	var childStart int64
	hasChildStart := false
	for depth := 0; depth < 32; depth++ {
		kp, err := unix.SysctlKinfoProc("kern.proc.pid", cur)
		if err != nil {
			return false
		}
		curStart := int64(kp.Proc.P_starttime.Sec)*1_000_000 + int64(kp.Proc.P_starttime.Usec)
		if hasChildStart && childStart < curStart {
			// A real child cannot have started strictly before its parent.
			return false
		}
		if cur == ancestorPID {
			if expectedAncestorStart > 0 && curStart != expectedAncestorStart {
				return false
			}
			return true
		}
		if cur <= 1 {
			return false
		}
		ppid := int(kp.Eproc.Ppid)
		if ppid <= 0 || ppid == cur {
			return false
		}
		childStart = curStart
		hasChildStart = true
		cur = ppid
	}
	return false
}

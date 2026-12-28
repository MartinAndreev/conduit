//go:build linux

package transport

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// PeerIdentity queries the Linux kernel via SO_PEERCRED for the peer UID and PID.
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
	var sockErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		ucred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if err != nil {
			sockErr = err
			return
		}
		creds.UIDVerified = true
		creds.UID = ucred.Uid
		if ucred.Pid > 0 {
			creds.PIDVerified = true
			creds.PID = int(ucred.Pid)
		}
	})
	if ctrlErr != nil {
		return PeerCredentials{}, fmt.Errorf("%w: %v", ErrPeerVerificationFailed, ctrlErr)
	}
	if sockErr != nil {
		return creds, fmt.Errorf("%w: SO_PEERCRED: %v", ErrPeerVerificationFailed, sockErr)
	}
	return creds, nil
}

// ProcessStartTime returns the Linux /proc/<pid>/stat starttime (clock ticks
// since boot) for pid, used to detect PID reuse.
func ProcessStartTime(pid int) (int64, bool) {
	_, start, ok := readLinuxStat(pid)
	return start, ok
}

// IsDescendantOf reports whether pid equals ancestorPID or descends from
// ancestorPID according to /proc/<pid>/stat while verifying monotonic child
// start times and expectedAncestorStart to prevent PID-reuse spoofing.
func IsDescendantOf(pid, ancestorPID int, expectedAncestorStart int64) bool {
	if pid <= 0 || ancestorPID <= 0 {
		return false
	}
	cur := pid
	var childStart int64
	hasChildStart := false
	for depth := 0; depth < 32; depth++ {
		ppid, curStart, ok := readLinuxStat(cur)
		if !ok {
			return false
		}
		if hasChildStart && childStart < curStart {
			return false
		}
		if cur == ancestorPID {
			if expectedAncestorStart > 0 && curStart != expectedAncestorStart {
				return false
			}
			return true
		}
		if cur <= 1 || ppid <= 0 || ppid == cur {
			return false
		}
		childStart = curStart
		hasChildStart = true
		cur = ppid
	}
	return false
}

func readLinuxStat(pid int) (ppid int, startTime int64, ok bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, false
	}
	text := string(data)
	closeParen := strings.LastIndexByte(text, ')')
	if closeParen < 0 || closeParen+2 >= len(text) {
		return 0, 0, false
	}
	fields := strings.Fields(text[closeParen+2:])
	// fields[0]=state (field 3), fields[1]=ppid (field 4), fields[19]=starttime (field 22).
	if len(fields) < 20 {
		return 0, 0, false
	}
	p, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, false
	}
	st, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return p, st, true
}

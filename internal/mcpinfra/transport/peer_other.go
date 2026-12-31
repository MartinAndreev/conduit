//go:build !darwin && !linux && !windows

package transport

import (
	"fmt"
	"net"
)

func PeerIdentity(_ net.Conn) (PeerCredentials, error) {
	return PeerCredentials{}, fmt.Errorf("%w: unsupported platform", ErrPeerVerificationFailed)
}

func ProcessStartTime(_ int) (int64, bool) {
	return 0, false
}

func IsDescendantOf(_, _ int, _ int64) bool {
	return false
}

//go:build windows

package transport

import (
	"net"
	"time"
)

// OwnerRoot is a fail-closed stub on Windows until the dedicated go-winio
// Named Pipe transport ticket is implemented (CON-4 decision D2).
type OwnerRoot struct {
	BaseRoot string
	OwnerDir string
}

// SessionEndpoint is a fail-closed stub on Windows.
type SessionEndpoint struct {
	SessionDir string
	SocketPath string
	Listener   net.Listener
}

func NewOwnerRoot(_ string) (*OwnerRoot, error) {
	return nil, ErrWindowsTransportUnsupported
}

func (r *OwnerRoot) OpenSessionEndpoint(_ string) (*SessionEndpoint, error) {
	return nil, ErrWindowsTransportUnsupported
}

func (r *OwnerRoot) Close() error { return nil }

func (e *SessionEndpoint) WriteSessionFile(_ string, _ []byte) (string, error) {
	return "", ErrWindowsTransportUnsupported
}

func (e *SessionEndpoint) Close() error { return nil }

func DialSession(_ string, _ time.Duration) (net.Conn, error) {
	return nil, ErrWindowsTransportUnsupported
}

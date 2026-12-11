package mcp

import (
	"net"
	"time"
)

// PeerCredentials captures kernel-reported identity of a local socket peer.
type PeerCredentials struct {
	UIDVerified bool
	UID         uint32
	PIDVerified bool
	PID         int
}

// AuthRequest is the decoded pre-MCP connection authentication frame.
type AuthRequest struct {
	Token string
}

// AuthResponse is the server's reply to AuthRequest.
type AuthResponse struct {
	OK      bool
	Code    string
	Message string
}

// OwnerRoot is the consumer-side port for one process's flocked MCP runtime
// directory (implemented by internal/mcpinfra/transport).
type OwnerRoot interface {
	BaseRoot() string
	OwnerDir() string
	OpenSessionEndpoint(shortID string) (SessionEndpoint, error)
	Close() error
}

// SessionEndpoint is the consumer-side port for one per-session private 0700
// directory and 0600 socket listener.
type SessionEndpoint interface {
	SessionDir() string
	SocketPath() string
	Listener() net.Listener
	WriteSessionFile(name string, data []byte) (string, error)
	Close() error
}

// Transport is the consumer-side port decoupling internal/app/mcp from
// OS-specific socket, peer-credential, and process-ancestry infrastructure
// (internal/mcpinfra/transport).
type Transport interface {
	OpenOwnerRoot(dataDir string) (OwnerRoot, error)
	PeerIdentity(conn net.Conn) (PeerCredentials, error)
	ProcessStartTime(pid int) (int64, bool)
	IsDescendantOf(pid, ancestorPID int, expectedAncestorStart int64) bool
	ReadAuthRequest(conn net.Conn, timeout time.Duration) (AuthRequest, error)
	WriteAuthResponse(conn net.Conn, resp AuthResponse, timeout time.Duration) error
}

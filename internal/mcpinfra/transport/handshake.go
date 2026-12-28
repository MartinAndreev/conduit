// Package transport implements sandbox-safe local IPC for Conduit's internal
// MCP server: per-process flocked runtime directories, per-session 0700 dirs
// and 0600 Unix domain sockets outside ~/.conduit, kernel peer-UID/PID
// verification, and bounded connection-level auth handshakes.
package transport

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	// AuthFrameType identifies the pre-MCP connection authentication frame.
	AuthFrameType = "conduit.mcp.auth"
	// AuthProtocolVersion is the current connection handshake version.
	AuthProtocolVersion = 1
	// DefaultPreAuthTimeout bounds the pre-auth handshake so an unauthenticated
	// sibling process cannot hold sockets open.
	DefaultPreAuthTimeout = 1 * time.Second
	// MaxAuthFrameBytes caps the size of one connection handshake frame.
	MaxAuthFrameBytes = 4096
)

var (
	// ErrAuthFrameTooLarge reports a handshake line exceeding MaxAuthFrameBytes.
	ErrAuthFrameTooLarge = errors.New("mcp auth handshake frame exceeds maximum size")
	// ErrInvalidAuthFrame reports a malformed connection auth frame.
	ErrInvalidAuthFrame = errors.New("invalid mcp auth handshake frame")
	// ErrPeerVerificationFailed reports that kernel peer identity could not be verified.
	ErrPeerVerificationFailed = errors.New("kernel peer identity verification failed")
	// ErrWindowsTransportUnsupported is returned on Windows until the dedicated
	// go-winio Named Pipe implementation is added (CON-4 decision D2).
	ErrWindowsTransportUnsupported = errors.New("windows named pipe mcp transport is not yet supported")
)

// PeerCredentials captures kernel-reported identity of the remote end of a
// local socket connection.
type PeerCredentials struct {
	UIDVerified bool
	UID         uint32
	PIDVerified bool
	PID         int
}

// AuthRequest is sent as the very first NDJSON frame by `conduit mcp-bridge`
// immediately after verifying the server's kernel peer PID. It intentionally
// does NOT carry a self-reported PID; the server relies solely on kernel peer PID.
type AuthRequest struct {
	Type    string `json:"type"`
	Version int    `json:"version"`
	Token   string `json:"token"`
}

// AuthResponse is the server's single-line reply to AuthRequest.
type AuthResponse struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// ReadAuthRequest reads one bounded AuthRequest line within timeout.
func ReadAuthRequest(conn net.Conn, timeout time.Duration) (AuthRequest, error) {
	if timeout <= 0 {
		timeout = DefaultPreAuthTimeout
	}
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return AuthRequest{}, fmt.Errorf("set auth read deadline: %w", err)
	}
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()

	line, err := readShortLine(conn, MaxAuthFrameBytes)
	if err != nil {
		return AuthRequest{}, err
	}
	var req AuthRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return AuthRequest{}, fmt.Errorf("%w: %v", ErrInvalidAuthFrame, err)
	}
	if req.Type != AuthFrameType || req.Version != AuthProtocolVersion || req.Token == "" {
		return AuthRequest{}, ErrInvalidAuthFrame
	}
	return req, nil
}

// WriteAuthResponse writes one AuthResponse NDJSON line within timeout.
func WriteAuthResponse(conn net.Conn, resp AuthResponse, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultPreAuthTimeout
	}
	if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
		return fmt.Errorf("set auth write deadline: %w", err)
	}
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()

	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = conn.Write(data)
	return err
}

// SendAuthHandshake sends AuthRequest and reads AuthResponse over conn.
func SendAuthHandshake(conn net.Conn, token string, timeout time.Duration) (AuthResponse, error) {
	if timeout <= 0 {
		timeout = DefaultPreAuthTimeout
	}
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return AuthResponse{}, fmt.Errorf("set handshake deadline: %w", err)
	}
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	data, err := json.Marshal(AuthRequest{
		Type:    AuthFrameType,
		Version: AuthProtocolVersion,
		Token:   token,
	})
	if err != nil {
		return AuthResponse{}, err
	}
	data = append(data, '\n')
	if _, err := conn.Write(data); err != nil {
		return AuthResponse{}, fmt.Errorf("write auth handshake: %w", err)
	}
	line, err := readShortLine(conn, MaxAuthFrameBytes)
	if err != nil {
		return AuthResponse{}, fmt.Errorf("read auth response: %w", err)
	}
	var resp AuthResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return AuthResponse{}, fmt.Errorf("decode auth response: %w", err)
	}
	return resp, nil
}

// readShortLine reads byte-by-byte up to '\n' without buffering past the
// newline so subsequent MCP JSON-RPC frames remain unread on conn.
func readShortLine(r io.Reader, maxBytes int) ([]byte, error) {
	buf := make([]byte, 0, 256)
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n > 0 {
			if b[0] == '\n' {
				return buf, nil
			}
			buf = append(buf, b[0])
			if len(buf) > maxBytes {
				return nil, ErrAuthFrameTooLarge
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(buf) > 0 {
				return buf, nil
			}
			return nil, err
		}
	}
}

// Keep bufio import unused-free if needed later; use explicitly in helper if required.
var _ = bufio.ErrBufferFull

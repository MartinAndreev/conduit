//go:build !windows

package transport

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOwnerRootParallelOwnersAndDeadSiblingSweep(t *testing.T) {
	dataDir := t.TempDir()

	// Owner 1 creates an active endpoint.
	root1, err := NewOwnerRoot(dataDir)
	if err != nil {
		t.Fatalf("NewOwnerRoot 1: %v", err)
	}
	defer root1.Close()

	ep1, err := root1.OpenSessionEndpoint("sess0001")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint 1: %v", err)
	}
	defer ep1.Close()

	cfgPath, err := ep1.WriteSessionFile("mcp.json", []byte(`{"mcpServers":{}}`))
	if err != nil {
		t.Fatalf("WriteSessionFile: %v", err)
	}
	if info, err := os.Lstat(ep1.SocketPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode mismatch: info=%v err=%v", info, err)
	}
	if info, err := os.Lstat(cfgPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config file mode mismatch: info=%v err=%v", info, err)
	}

	// Simulate a dead sibling owner directory (unlocked .owner.lock + stale socket).
	deadOwner := filepath.Join(root1.BaseRoot, "999999-dead")
	deadSess := filepath.Join(deadOwner, "stale001")
	if err := os.MkdirAll(deadSess, 0o700); err != nil {
		t.Fatalf("mkdir dead sibling: %v", err)
	}
	if err := os.WriteFile(filepath.Join(deadOwner, ownerLockFileName), nil, 0o600); err != nil {
		t.Fatalf("write dead owner lock: %v", err)
	}
	staleSock := filepath.Join(deadSess, socketFileName)
	staleLn, err := net.Listen("unix", staleSock)
	if err != nil {
		t.Fatalf("listen stale sock: %v", err)
	}
	// Close listener without unlinking? net.Listen unlinks on Close, so create a regular stale config file too.
	_ = staleLn.Close()
	if err := os.WriteFile(filepath.Join(deadSess, "mcp.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("write stale mcp.json: %v", err)
	}

	// Owner 2 starts for the SAME dataDir: must sweep deadOwner, must NOT touch live root1/ep1!
	root2, err := NewOwnerRoot(dataDir)
	if err != nil {
		t.Fatalf("NewOwnerRoot 2: %v", err)
	}
	defer root2.Close()

	if _, err := os.Lstat(deadOwner); !os.IsNotExist(err) {
		t.Fatalf("dead sibling dir should have been swept, got err=%v", err)
	}
	if _, err := os.Lstat(ep1.SocketPath); err != nil {
		t.Fatalf("live sibling socket was erroneously deleted: %v", err)
	}
	if _, err := os.Lstat(cfgPath); err != nil {
		t.Fatalf("live sibling mcp.json was erroneously deleted: %v", err)
	}
}

func TestPeerIdentityAndHandshake(t *testing.T) {
	dataDir := t.TempDir()
	root, err := NewOwnerRoot(dataDir)
	if err != nil {
		t.Fatalf("NewOwnerRoot: %v", err)
	}
	defer root.Close()

	ep, err := root.OpenSessionEndpoint("sess0002")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint: %v", err)
	}
	defer ep.Close()

	errCh := make(chan error, 1)
	go func() {
		conn, err := ep.Listener.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()
		creds, err := PeerIdentity(conn)
		if err != nil {
			errCh <- err
			return
		}
		if !creds.UIDVerified || creds.UID != uint32(os.Getuid()) {
			errCh <- ErrPeerVerificationFailed
			return
		}
		startTime, ok := ProcessStartTime(os.Getpid())
		if !ok || startTime <= 0 {
			errCh <- ErrPeerVerificationFailed
			return
		}
		if !creds.PIDVerified || creds.PID != os.Getpid() || !IsDescendantOf(creds.PID, os.Getpid(), startTime) {
			errCh <- ErrPeerVerificationFailed
			return
		}
		// Mismatched ancestor start time (PID reuse) must fail closed!
		if IsDescendantOf(creds.PID, os.Getpid(), startTime+1) {
			errCh <- ErrPeerVerificationFailed
			return
		}
		req, err := ReadAuthRequest(conn, time.Second)
		if err != nil {
			errCh <- err
			return
		}
		if req.Token != "tok-abc" {
			_ = WriteAuthResponse(conn, AuthResponse{OK: false, Code: "unauthorized"}, time.Second)
			errCh <- ErrInvalidAuthFrame
			return
		}
		errCh <- WriteAuthResponse(conn, AuthResponse{OK: true}, time.Second)
	}()

	conn, err := DialSession(ep.SocketPath, time.Second)
	if err != nil {
		t.Fatalf("DialSession: %v", err)
	}
	defer conn.Close()

	srvCreds, err := PeerIdentity(conn)
	if err != nil {
		t.Fatalf("client PeerIdentity: %v", err)
	}
	if !srvCreds.PIDVerified || srvCreds.PID != os.Getpid() {
		t.Fatalf("client saw unexpected server PID: %+v", srvCreds)
	}

	resp, err := SendAuthHandshake(conn, "tok-abc", time.Second)
	if err != nil || !resp.OK {
		t.Fatalf("SendAuthHandshake failed: resp=%+v err=%v", resp, err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server side error: %v", err)
	}
}

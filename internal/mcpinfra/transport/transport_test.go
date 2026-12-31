package transport

import (
	"net"
	"os"
	"os/exec"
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
	defer os.RemoveAll(root1.BaseRoot)

	ep1, err := root1.OpenSessionEndpoint("sess0001")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint 1: %v", err)
	}
	defer ep1.Close()

	cfgPath, err := ep1.WriteSessionFile("mcp.json", []byte(`{"mcpServers":{}}`))
	if err != nil {
		t.Fatalf("WriteSessionFile: %v", err)
	}
	if info, err := os.Lstat(ep1.SocketPath); err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket is missing: info=%v err=%v", info, err)
	}
	for _, path := range []string{ep1.SocketPath, cfgPath} {
		requireOnlyThisUser(t, path)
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

	if err := root1.Close(); err != nil {
		t.Fatalf("close owner 1: %v", err)
	}
	if _, err := os.Lstat(root1.OwnerDir); !os.IsNotExist(err) {
		t.Fatalf("a closed owner must leave nothing behind, got err=%v", err)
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

// The process at the other end is a different one here, as with a real harness.
func TestPeerIdentityOfAStartedProcess(t *testing.T) {
	if path := os.Getenv("CONDUIT_TEST_DIAL"); path != "" {
		conn, err := DialSession(path, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Read(make([]byte, 1))
		return
	}
	root, err := NewOwnerRoot(t.TempDir())
	if err != nil {
		t.Fatalf("NewOwnerRoot: %v", err)
	}
	defer os.RemoveAll(root.BaseRoot)
	defer root.Close()
	ep, err := root.OpenSessionEndpoint("sess0003")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint: %v", err)
	}
	defer ep.Close()

	child := exec.Command(os.Args[0], "-test.run=^TestPeerIdentityOfAStartedProcess$")
	child.Env = append(os.Environ(), "CONDUIT_TEST_DIAL="+ep.SocketPath)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = child.Wait() }()
	if err := ep.Listener.(*net.UnixListener).SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := ep.Listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	creds, err := PeerIdentity(conn)
	if err != nil {
		t.Fatalf("PeerIdentity: %v", err)
	}
	if !creds.PIDVerified || creds.PID != child.Process.Pid || !creds.UIDVerified || creds.UID != uint32(os.Getuid()) {
		t.Fatalf("unexpected peer %+v, want process %d of this user", creds, child.Process.Pid)
	}
	own, ok := ProcessStartTime(os.Getpid())
	if !ok {
		t.Fatal("own start time is unknown")
	}
	if !IsDescendantOf(creds.PID, os.Getpid(), own) {
		t.Fatal("a started process must count as a descendant")
	}
	if IsDescendantOf(os.Getpid(), creds.PID, 0) {
		t.Fatal("a parent must not count as a descendant of its child")
	}
}

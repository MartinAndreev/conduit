//go:build !windows

package bridge

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
)

func TestBridgeRefusesToSendTokenOnOwnerPIDMismatch(t *testing.T) {
	dataDir := t.TempDir()
	root, err := transport.NewOwnerRoot(dataDir)
	if err != nil {
		t.Fatalf("NewOwnerRoot: %v", err)
	}
	defer root.Close()

	ep, err := root.OpenSessionEndpoint("sesspid1")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint: %v", err)
	}
	defer ep.Close()

	// Rogue listener waits to see if bridge transmits ANY bytes (token).
	receivedBytes := make(chan []byte, 1)
	go func() {
		conn, err := ep.Listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		data, _ := io.ReadAll(conn)
		receivedBytes <- data
	}()

	var stdout bytes.Buffer
	secretToken := "super-secret-do-not-leak-token"
	err = Run(context.Background(), Config{
		SocketPath: ep.SocketPath,
		OwnerPID:   os.Getpid() + 12345, // wrong expected owner PID!
		TokenEnv:   "CONDUIT_MCP_TOKEN",
		Stdin:      strings.NewReader(""),
		Stdout:     &stdout,
		LookupEnv:  func(string) (string, bool) { return secretToken, true },
		Unsetenv:   func(string) error { return nil },
	})
	if err == nil {
		t.Fatal("expected PID mismatch error, got nil")
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error leaked secret token: %v", err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout must stay completely empty on error, got %q", stdout.String())
	}
	if got := <-receivedBytes; len(got) != 0 {
		t.Fatalf("bridge leaked bytes (%q) to rogue listener before verifying owner PID!", string(got))
	}
}

func TestBridgeRelaysNDJSONAndUnsetsTokenEnv(t *testing.T) {
	dataDir := t.TempDir()
	root, err := transport.NewOwnerRoot(dataDir)
	if err != nil {
		t.Fatalf("NewOwnerRoot: %v", err)
	}
	defer root.Close()

	ep, err := root.OpenSessionEndpoint("sessrel1")
	if err != nil {
		t.Fatalf("OpenSessionEndpoint: %v", err)
	}
	defer ep.Close()

	go func() {
		conn, err := ep.Listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		req, err := transport.ReadAuthRequest(conn, time.Second)
		if err != nil || req.Token != "good-token" {
			_ = transport.WriteAuthResponse(conn, transport.AuthResponse{OK: false, Code: "unauthorized"}, time.Second)
			return
		}
		_ = transport.WriteAuthResponse(conn, transport.AuthResponse{OK: true}, time.Second)
		// Echo one MCP ping reply.
		buf := make([]byte, 512)
		n, err := conn.Read(buf)
		if err == nil && n > 0 {
			_, _ = conn.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"))
		}
	}()

	unsetCalled := false
	inR, inW := io.Pipe()
	var stdout bytes.Buffer

	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), Config{
			SocketPath: ep.SocketPath,
			OwnerPID:   os.Getpid(),
			TokenEnv:   "CONDUIT_MCP_TOKEN",
			Stdin:      inR,
			Stdout:     &stdout,
			LookupEnv:  func(string) (string, bool) { return "good-token", true },
			Unsetenv:   func(string) error { unsetCalled = true; return nil },
		})
	}()

	_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
	time.Sleep(50 * time.Millisecond)
	_ = inW.Close()

	if err := <-done; err != nil {
		t.Fatalf("bridge Run returned error: %v", err)
	}
	if !unsetCalled {
		t.Fatal("bridge must unset token environment variable immediately")
	}
	if strings.TrimSpace(stdout.String()) != `{"jsonrpc":"2.0","id":1,"result":{}}` {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
}

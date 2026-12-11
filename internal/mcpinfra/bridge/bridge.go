// Package bridge implements the sandbox-safe stdio-to-socket MCP relay used by
// `conduit mcp-bridge`. It verifies the server's kernel peer PID BEFORE
// transmitting the ephemeral session token, keeps stdout strictly clean for
// MCP JSON-RPC NDJSON frames, and exits promptly on stdin EOF or socket close.
package bridge

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/mcp/protocol"
	"github.com/MartinAndreev/conduit/internal/mcp/rules"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
)

// DefaultTokenEnv is the default environment variable holding the ephemeral
// session token passed to `conduit mcp-bridge`.
const DefaultTokenEnv = mcp.DefaultTokenEnv

// Config configures one `conduit mcp-bridge` invocation.
type Config struct {
	SocketPath   string
	OwnerPID     int
	TokenEnv     string
	Stdin        io.Reader
	Stdout       io.Writer
	DialTimeout  time.Duration
	AuthTimeout  time.Duration
	MaxLineBytes int
	// LookupEnv and Unsetenv default to os.LookupEnv / os.Unsetenv.
	LookupEnv func(string) (string, bool)
	Unsetenv  func(string) error
}

// Run validates configuration, reads and unsets the token env var, dials the
// per-session socket, verifies kernel peer UID & OwnerPID before sending the
// token, authenticates, and relays bounded NDJSON frames between stdin/stdout
// and the socket until EOF, revocation, or cancellation.
func Run(ctx context.Context, cfg Config) error {
	tokenEnv := strings.TrimSpace(cfg.TokenEnv)
	if tokenEnv == "" {
		tokenEnv = DefaultTokenEnv
	}
	lookup := cfg.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	unset := cfg.Unsetenv
	if unset == nil {
		unset = os.Unsetenv
	}
	token, _ := lookup(tokenEnv)
	_ = unset(tokenEnv)

	decision := rules.DecideBridgeConfig(rules.BridgeConfigFacts{
		SocketPath: cfg.SocketPath,
		OwnerPID:   cfg.OwnerPID,
		TokenEnv:   tokenEnv,
		TokenValue: token,
	})
	if decision.Kind != rules.BridgeConfigValid {
		return errors.New(decision.Reason)
	}

	stdin := cfg.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	stdout := cfg.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	maxLine := cfg.MaxLineBytes
	if maxLine <= 0 {
		maxLine = protocol.DefaultMaxLineBytes
	}

	conn, err := transport.DialSession(cfg.SocketPath, cfg.DialTimeout)
	if err != nil {
		return fmt.Errorf("connect mcp session socket: %w", err)
	}
	defer conn.Close()

	// Mutual peer verification (CON-4 H1): verify the listening server's kernel
	// UID and PID BEFORE transmitting the ephemeral session token so a rogue
	// same-UID socket swapper can never harvest the token.
	creds, err := transport.PeerIdentity(conn)
	if err != nil {
		return fmt.Errorf("verify mcp server identity: %w", err)
	}
	if !creds.UIDVerified || creds.UID != uint32(os.Getuid()) {
		return errors.New("mcp server UID does not match current user; refusing to send token")
	}
	if !creds.PIDVerified || creds.PID != cfg.OwnerPID {
		return fmt.Errorf("mcp server PID mismatch (expected %d, got %d); refusing to send token", cfg.OwnerPID, creds.PID)
	}

	authResp, err := transport.SendAuthHandshake(conn, token, cfg.AuthTimeout)
	if err != nil {
		return fmt.Errorf("mcp auth handshake failed: %w", err)
	}
	if !authResp.OK {
		code := authResp.Code
		if code == "" {
			code = "unauthorized"
		}
		return fmt.Errorf("mcp auth rejected (%s): %s", code, authResp.Message)
	}

	return relayNDJSON(ctx, stdin, stdout, conn, maxLine)
}

func relayNDJSON(ctx context.Context, stdin io.Reader, stdout io.Writer, conn net.Conn, maxLine int) error {
	relayCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	stopWatch := context.AfterFunc(relayCtx, func() {
		_ = conn.Close()
	})
	defer stopWatch()

	errCh := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	// stdin -> socket
	go func() {
		defer wg.Done()
		defer cancel()
		if err := copyBoundedLines(conn, stdin, maxLine); err != nil && !errors.Is(err, io.EOF) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	// socket -> stdout (strictly raw MCP NDJSON lines only)
	go func() {
		defer wg.Done()
		defer cancel()
		if err := copyBoundedLines(stdout, conn, maxLine); err != nil && !errors.Is(err, io.EOF) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	firstErr := <-errCh
	cancel()
	_ = conn.Close()
	// Wait briefly for socket->stdout goroutine; stdin reader may be blocked on OS
	// pipe in CLI usage, so if ctx/socket closed first we don't deadlock on stdin.
	waitDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(100 * time.Millisecond):
	}

	if relayCtx.Err() != nil && ctx.Err() == nil && errors.Is(firstErr, net.ErrClosed) {
		return nil
	}
	if errors.Is(firstErr, net.ErrClosed) {
		return nil
	}
	return firstErr
}

func copyBoundedLines(dst io.Writer, src io.Reader, maxLine int) error {
	r := bufio.NewReaderSize(src, 16*1024)
	for {
		line, err := readLineBounded(r, maxLine)
		if len(line) > 0 {
			if line[len(line)-1] != '\n' {
				line = append(line, '\n')
			}
			if _, werr := dst.Write(line); werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
	}
}

func readLineBounded(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > maxBytes {
			return nil, protocol.ErrLineTooLong
		}
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return buf, io.EOF
		}
		return nil, err
	}
}

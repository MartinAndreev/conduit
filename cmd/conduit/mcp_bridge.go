package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/MartinAndreev/conduit/internal/mcpinfra/bridge"
)

func runMCPBridgeCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("conduit mcp-bridge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socketPath := fs.String("socket", "", "per-session MCP Unix socket path (required)")
	ownerPID := fs.Int("owner-pid", 0, "expected kernel peer PID of the owning Conduit process (required)")
	tokenEnv := fs.String("token-env", bridge.DefaultTokenEnv, "environment variable containing the ephemeral MCP session token")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Conduit — sandbox-safe MCP stdio bridge")
		fmt.Fprintln(stderr, "Usage: conduit mcp-bridge --socket PATH --owner-pid PID [--token-env VAR]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "unsupported mcp-bridge argument: %s\n", fs.Arg(0))
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := bridge.Run(ctx, bridge.Config{
		SocketPath: *socketPath,
		OwnerPID:   *ownerPID,
		TokenEnv:   *tokenEnv,
		Stdin:      stdin,
		Stdout:     stdout,
	}); err != nil {
		fmt.Fprintf(stderr, "conduit mcp-bridge: %v\n", err)
		return 1
	}
	return 0
}

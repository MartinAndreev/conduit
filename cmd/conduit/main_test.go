package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

// This helper enters the actual CLI parser, including its help exit, without
// launching plain Conduit or any real harness. Output proves it stayed on the
// informational path rather than entering the terminal application.
func TestInformationalCLI(t *testing.T) {
	if os.Getenv("CONDUIT_CLI_HELPER") == "1" {
		arguments := strings.Split(os.Getenv("CONDUIT_CLI_ARGUMENTS"), " ")
		os.Args = append([]string{"conduit"}, arguments...)
		flag.CommandLine = flag.NewFlagSet("conduit", flag.ExitOnError)
		flag.CommandLine.Usage = func() { flag.Usage() }
		main()
		return
	}
	for _, fixture := range []struct{ arguments, expected string }{
		{"--lang de --help", "Run without flags"},
		{"--lang bg --version", "conduit 0.0.0-dev"},
		{"daemon --help", "headless local daemon"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInformationalCLI$")
		command.Env = append(os.Environ(), "CONDUIT_CLI_HELPER=1", "CONDUIT_CLI_ARGUMENTS="+fixture.arguments)
		output, err := command.CombinedOutput()
		cancel()
		if err != nil || !strings.Contains(string(output), fixture.expected) {
			t.Fatalf("%s: %v, %s", fixture.arguments, err, output)
		}
	}
}

func TestDaemonCLISingleInstanceAndGracefulShutdown(t *testing.T) {
	if os.Getenv("CONDUIT_DAEMON_SUBPROCESS") == "1" {
		home := os.Getenv("CONDUIT_DAEMON_HOME")
		os.Exit(runDaemonCommand([]string{"--home", home, "--shutdown-timeout", "2s"}, os.Stdout, os.Stderr))
	}

	base := ""
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	homeDir, err := os.MkdirTemp(base, "cnd-c-*")
	if err != nil {
		homeDir, err = os.MkdirTemp("", "cnd-c-*")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeDir) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	daemonCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDaemonCLISingleInstanceAndGracefulShutdown$")
	daemonCmd.Env = append(os.Environ(),
		"CONDUIT_DAEMON_SUBPROCESS=1",
		"CONDUIT_DAEMON_HOME="+homeDir,
	)
	if err := daemonCmd.Start(); err != nil {
		t.Fatalf("start first daemon subprocess: %v", err)
	}

	descriptorPath := filepath.Join(homeDir, ".conduit", "daemon.json")
	var c *client.Client
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var discoverErr error
		c, discoverErr = client.Discover(ctx, descriptorPath, client.Options{PreferUnixSocket: true})
		if discoverErr == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if c == nil {
		_ = daemonCmd.Process.Kill()
		_ = daemonCmd.Wait()
		t.Fatalf("daemon did not publish %s in time", descriptorPath)
	}
	defer c.Close()

	health, err := c.Health(ctx)
	if err != nil || health.State != domain.StateRunning {
		_ = daemonCmd.Process.Kill()
		_ = daemonCmd.Wait()
		t.Fatalf("Health = %+v, err=%v", health, err)
	}

	// Second daemon on the same home directory must exit non-zero immediately.
	secondCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDaemonCLISingleInstanceAndGracefulShutdown$")
	secondCmd.Env = append(os.Environ(),
		"CONDUIT_DAEMON_SUBPROCESS=1",
		"CONDUIT_DAEMON_HOME="+homeDir,
	)
	out, err := secondCmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("expected second daemon to fail with non-zero exit, got err=%v output=%s", err, string(out))
	}
	if !strings.Contains(string(out), "already running") {
		t.Fatalf("expected already running message, got: %s", string(out))
	}

	// Shut down first daemon gracefully over API and confirm clean exit 0.
	if err := c.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := daemonCmd.Wait(); err != nil {
		t.Fatalf("first daemon exited with error: %v", err)
	}
}

func TestDaemonCLIGracefulShutdownOnSIGTERM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM test applies on Unix platforms")
	}

	homeDir, err := os.MkdirTemp(testtemp.Root(), "cnd-sig-*")
	if err != nil {
		homeDir, err = os.MkdirTemp("", "cnd-sig-*")
		if err != nil {
			t.Fatalf("MkdirTemp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(homeDir) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	daemonCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDaemonCLISingleInstanceAndGracefulShutdown$")
	daemonCmd.Env = append(os.Environ(),
		"CONDUIT_DAEMON_SUBPROCESS=1",
		"CONDUIT_DAEMON_HOME="+homeDir,
	)
	if err := daemonCmd.Start(); err != nil {
		t.Fatalf("start daemon subprocess: %v", err)
	}

	descriptorPath := filepath.Join(homeDir, ".conduit", "daemon.json")
	var c *client.Client
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var discoverErr error
		c, discoverErr = client.Discover(ctx, descriptorPath, client.Options{PreferUnixSocket: true})
		if discoverErr == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if c == nil {
		_ = daemonCmd.Process.Kill()
		_ = daemonCmd.Wait()
		t.Fatalf("daemon did not publish %s in time", descriptorPath)
	}
	c.Close()

	if err := daemonCmd.Process.Signal(syscall.SIGTERM); err != nil {
		_ = daemonCmd.Process.Kill()
		_ = daemonCmd.Wait()
		t.Fatalf("signal SIGTERM: %v", err)
	}
	if err := daemonCmd.Wait(); err != nil {
		t.Fatalf("daemon did not exit cleanly on SIGTERM: %v", err)
	}
	if _, err := os.Stat(descriptorPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected daemon.json to be removed after SIGTERM; stat err=%v", err)
	}
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/startup"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/presentation/i18n"
	"github.com/MartinAndreev/conduit/internal/startupinfra"
	"github.com/MartinAndreev/conduit/internal/tui"
)

func runTUICommand(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	homeOverride := fs.String("home", "", "override user home directory for ~/.conduit")
	autoStart := fs.Bool("auto-start", true, "automatically start the local conduit daemon if not running")
	startupOnly := fs.Bool("startup", false, "run the startup diagnostics screen instead of the daemon workbench TUI")
	language := fs.String("lang", "en", "interface language: en or bg")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Conduit TUI — lightweight terminal client connected to the local Go daemon")
		fmt.Fprintln(stderr, "Usage: conduit tui [--home PATH] [--auto-start=true] [--startup] [--lang en|bg]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if *startupOnly {
		if err := tui.RunLocale(
			startup.Service{
				Repository: startupinfra.Files{},
				Detector:   startupinfra.Detector{},
				Migrator:   startupinfra.Files{},
			},
			i18n.Normalize(*language),
		); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := connectTUIDaemon(ctx, strings.TrimSpace(*homeOverride), *autoStart)
	if err != nil {
		fmt.Fprintf(stderr, "conduit tui: %v\n", err)
		return 1
	}
	defer client.Close()

	if err := tui.RunWorkbench(ctx, tui.NewDaemonBackend(client)); err != nil {
		fmt.Fprintf(stderr, "conduit tui: %v\n", err)
		return 1
	}
	return 0
}

func connectTUIDaemon(ctx context.Context, homeOverride string, autoStart bool) (*daemonclient.Client, error) {
	homeFn := os.UserHomeDir
	if homeOverride != "" {
		homeFn = func() (string, error) { return homeOverride, nil }
	}
	paths, err := lock.ResolvePaths(ctx, homeFn)
	if err != nil {
		return nil, fmt.Errorf("resolve daemon paths: %w", err)
	}

	if c, ok := probeHealthyDaemon(ctx, paths.DescriptorFile); ok {
		return c, nil
	}
	if !autoStart {
		return nil, fmt.Errorf("no healthy daemon found at %s (start one with 'conduit daemon')", paths.DescriptorFile)
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate conduit executable for auto-start: %w", err)
	}
	daemonArgs := []string{"daemon"}
	if homeOverride != "" {
		daemonArgs = append(daemonArgs, "--home", homeOverride)
	}
	cmd := exec.Command(exe, daemonArgs...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("auto-start conduit daemon: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if c, ok := probeHealthyDaemon(ctx, paths.DescriptorFile); ok {
			return c, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, fmt.Errorf("daemon did not become ready at %s within 6s (start 'conduit daemon' to see the reason)", paths.DescriptorFile)
}

func probeHealthyDaemon(ctx context.Context, descriptorPath string) (*daemonclient.Client, bool) {
	for _, preferUnix := range []bool{true, false} {
		c, err := daemonclient.Discover(ctx, descriptorPath, daemonclient.Options{
			PreferUnixSocket: preferUnix,
			HTTPTimeout:      4 * time.Second,
		})
		if err != nil {
			continue
		}
		hCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		health, herr := c.Health(hCtx)
		cancel()
		if herr == nil && health.State == domaindaemon.StateRunning {
			return c, true
		}
		c.Close()
	}
	return nil, false
}

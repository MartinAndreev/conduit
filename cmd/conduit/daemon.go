package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/app/projects"
	"github.com/MartinAndreev/conduit/internal/app/startup"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/mcpinfra/transport"
	"github.com/MartinAndreev/conduit/internal/projectinfra"
	"github.com/MartinAndreev/conduit/internal/startupinfra"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/storage/turso/catalog"
)

type dataDirLocker struct {
	paths lock.Paths
}

func (l dataDirLocker) Acquire(ctx context.Context) (appdaemon.LockHandle, error) {
	return lock.Acquire(ctx, l.paths)
}

func runDaemonCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("conduit daemon", flag.ContinueOnError)
	fs.SetOutput(stderr)
	homeOverride := fs.String("home", "", "override user home directory (uses <home>/.conduit)")
	listenAddr := fs.String("listen", appdaemon.DefaultListenAddr, "loopback HTTP/WS bind address")
	shutdownTimeout := fs.Duration("shutdown-timeout", appdaemon.DefaultShutdownTimeout, "bounded graceful shutdown timeout")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Conduit — headless local daemon")
		fmt.Fprintln(stderr, "Usage: conduit daemon [--home PATH] [--listen ADDR] [--shutdown-timeout DURATION]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "unsupported daemon argument: %s\n", fs.Arg(0))
		return 2
	}

	var homeFn func() (string, error)
	if *homeOverride != "" {
		override := *homeOverride
		homeFn = func() (string, error) { return override, nil }
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	paths, err := lock.ResolvePaths(sigCtx, homeFn)
	if err != nil {
		fmt.Fprintf(stderr, "resolve daemon paths: %v\n", err)
		return 1
	}
	catalogPath, err := projectinfra.ResolveCatalogPath(sigCtx, homeFn)
	if err != nil {
		fmt.Fprintf(stderr, "resolve catalog path: %v\n", err)
		return 1
	}

	files := startupinfra.Files{Home: homeFn}
	startupSvc := startup.Service{
		Repository: files,
		Detector:   startupinfra.Detector{},
		Migrator:   files,
	}
	projectsSvc := projects.Service{
		Repository:  catalog.Store{Path: catalogPath},
		Directories: projectinfra.Directories{},
	}

	var svc *appdaemon.Service
	var mcpRT appdaemon.MCPRuntime
	rt, mcpErr := buildDaemonMCPRuntime(paths.DataDir, homeFn, func() appdaemon.BotsService {
		if svc == nil {
			return nil
		}
		return svc.Bots()
	}, func(kind string, payload any) {
		if svc != nil {
			_, _ = svc.Bus().Publish(kind, payload)
		}
	})
	if mcpErr != nil && !errors.Is(mcpErr, transport.ErrWindowsTransportUnsupported) {
		fmt.Fprintf(stderr, "initialize daemon mcp runtime: %v\n", mcpErr)
		return 1
	}
	if mcpErr == nil {
		mcpRT = rt
	}

	svc, err = appdaemon.New(appdaemon.Config{
		Locker:     dataDirLocker{paths: paths},
		Startup:    startupSvc,
		Projects:   projectsSvc,
		MCPRuntime: mcpRT,
		ListenAddr: *listenAddr,
		OnLockAcquired: func(lockCtx context.Context) error {
			// Open conduit.db strictly AFTER acquiring the single-writer lock
			// so a second daemon never touches the database and DataDir exists.
			store, openErr := turso.Open(lockCtx, filepath.Join(paths.DataDir, "conduit.db"))
			if openErr != nil {
				return fmt.Errorf("open daemon state store: %w", openErr)
			}
			svc.RegisterCloser(store)
			botsSvc := buildBotsService(paths.DataDir, store, catalogPathResolver{catalog: projectsSvc}, func(kind string, payload any) {
				_, _ = svc.Bus().Publish(kind, payload)
			})
			svc.SetBots(botsSvc)
			return nil
		},
		ShutdownTimeout: *shutdownTimeout,
	})
	if err != nil {
		if mcpRT != nil {
			_ = mcpRT.Shutdown(context.Background())
		}
		fmt.Fprintf(stderr, "initialize daemon: %v\n", err)
		return 1
	}

	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(sigCtx, srv)
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyRunning) {
			fmt.Fprintf(stderr, "conduit daemon is already running for %s\n", paths.DataDir)
			return 1
		}
		fmt.Fprintf(stderr, "start daemon: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "conduit daemon ready instance=%s http=%s\n", info.InstanceID, info.HTTPURL)

	select {
	case <-sigCtx.Done():
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			fmt.Fprintf(stderr, "daemon shutdown incomplete (pending=%d): %v\n", len(report.Pending), report.Err)
			return 1
		}
		return 0
	case <-svc.Done():
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			fmt.Fprintf(stderr, "daemon shutdown incomplete (pending=%d): %v\n", len(report.Pending), report.Err)
			return 1
		}
		return 0
	}
}

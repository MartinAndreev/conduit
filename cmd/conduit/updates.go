package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	domain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

// buildUpdatesService also repairs an update that a crash interrupted. It runs
// under the lock of the data folder.
func buildUpdatesService(svc *appdaemon.Service, chatSvc *appchat.Service, dataDir string, daemonArgs []string) *appupdates.Service {
	installation := updatesinfra.RunningInstallation()
	recovery, err := updatesinfra.Recover(installation)
	if err != nil {
		slog.Warn("leftovers of an update could not be cleaned", "error", err)
	} else if recovery.Interrupted {
		slog.Info("ended an interrupted update", "from", recovery.From, "to", recovery.To, "updated", recovery.Updated, "reason", recovery.Reason)
	}
	workDir, _ := os.Getwd()
	return appupdates.NewService(appupdates.Config{
		Version:      buildinfo.Version(),
		Development:  buildinfo.IsDevelopment(),
		SourceTime:   buildinfo.SourceTime(),
		Installation: installation,
		DataDir:      dataDir,
		Daemon:       updatesinfra.DaemonStart{Args: append([]string{"daemon"}, daemonArgs...), WorkDir: workDir, DataDir: dataDir},
		Recovery:     recovery,
		StopDaemon: func() {
			go func() { _ = svc.Shutdown(context.Background()) }()
		},
		RunningTurns:  chatSvc.ActiveTurns,
		OpenTerminals: svc.ActivePTYCount,
		PublishLive: func(kind string, payload any) {
			_, _ = svc.Bus().Publish(kind, payload)
		},
	})
}

// runUpdateHelper is the last part of an update. The daemon starts it and then
// ends, so it writes to a log of its own.
func runUpdateHelper(args []string, stdout io.WriteCloser, stderr io.Writer) int {
	if len(args) != 1 || !filepath.IsAbs(args[0]) {
		fmt.Fprintln(stderr, "this command is a part of the update and is not for direct use")
		return 2
	}
	// A half of an update is worse than a late end of the session.
	signal.Ignore(os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	area := updatesinfra.Area{Dir: args[0]}
	journal, err := area.ReadJournal()
	if err != nil {
		fmt.Fprintf(stderr, "read the journal of the update: %v\n", err)
		return 1
	}
	if log, err := os.OpenFile(filepath.Join(journal.Daemon.DataDir, "update.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err == nil {
		defer log.Close()
		slog.SetDefault(slog.New(slog.NewJSONHandler(log, nil)))
	}
	err = appupdates.Helper{
		Area: area,
		Ready: func() {
			fmt.Fprintln(stdout, updatesinfra.HelperReady)
			_ = stdout.Close()
		},
		TryTakeDaemon: tryTakeDaemonLock,
		DaemonVersion: runningDaemonVersion,
	}.Run(context.Background())
	if err != nil {
		slog.Error("update helper", "error", err)
		return 1
	}
	return 0
}

func tryTakeDaemonLock(ctx context.Context, dataDir string) (func() error, bool, error) {
	paths, err := lock.PathsFromDataDir(dataDir)
	if err != nil {
		return nil, false, err
	}
	handle, err := lock.Acquire(ctx, paths)
	if errors.Is(err, domain.ErrAlreadyRunning) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return handle.Release, true, nil
}

func runningDaemonVersion(ctx context.Context, dataDir string) string {
	paths, err := lock.PathsFromDataDir(dataDir)
	if err != nil {
		return ""
	}
	client, healthy := probeHealthyDaemon(ctx, paths.DescriptorFile)
	if !healthy {
		return ""
	}
	defer client.Close()
	health, err := client.Health(ctx)
	if err != nil {
		return ""
	}
	return health.Version
}

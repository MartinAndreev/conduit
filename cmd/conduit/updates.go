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
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

// errOtherVersionInstalled means that the repair of an update put another version
// in place of the program that runs.
var errOtherVersionInstalled = errors.New("another version of Conduit is installed now")

// recoverUpdate ends an update that a crash interrupted. It runs under the lock of
// the data folder and before anything opens the data.
func recoverUpdate(ctx context.Context, dataDir string) error {
	restart, err := appupdates.Recover(updatesinfra.Recoverer{
		Installation: updatesinfra.RunningInstallation(),
		Version:      buildinfo.Version(),
		DataDir:      dataDir,
		LockData: func(other string) (func() error, bool, error) {
			if other == dataDir {
				return func() error { return nil }, true, nil
			}
			return lock.TryAcquire(ctx, other)
		},
	})
	if err != nil {
		return fmt.Errorf("%w\nConduit does not start until your data is complete. Free some space if the disk is full, and start it again", err)
	}
	if restart {
		return errOtherVersionInstalled
	}
	return nil
}

func confirmUpdate(dataDir string) {
	if err := updatesinfra.ConfirmStart(updatesinfra.RunningInstallation(), dataDir); err != nil {
		slog.Warn("the end of an update could not be noted", "error", err)
	}
	if err := updatesinfra.NoteInstalledVersion(updatesinfra.RunningInstallation(), buildinfo.Version()); err != nil {
		slog.Warn("the list of apps has another version of Conduit", "error", err)
	}
}

func buildUpdatesService(svc *appdaemon.Service, chatSvc *appchat.Service, dataDir string, daemonArgs []string) *appupdates.Service {
	workDir, _ := os.Getwd()
	return appupdates.NewService(appupdates.Config{
		Version:      buildinfo.Version(),
		Development:  buildinfo.IsDevelopment(),
		SourceTime:   buildinfo.SourceTime(),
		Installation: updatesinfra.RunningInstallation(),
		DataDir:      dataDir,
		Daemon:       updatesinfra.DaemonStart{Args: append([]string{"daemon"}, daemonArgs...), WorkDir: workDir, DataDir: dataDir},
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
		TryTakeDaemon: lock.TryAcquire,
		DaemonVersion: runningDaemonVersion,
	}.Run(context.Background())
	if err != nil {
		slog.Error("update helper", "error", err)
		return 1
	}
	return 0
}

func runningDaemonVersion(ctx context.Context, dataDir string) string {
	paths, err := lock.PathsFromDataDir(dataDir)
	if err != nil {
		return ""
	}
	client, health, runs := daemonclient.DiscoverRunning(ctx, paths.DescriptorFile)
	if !runs {
		return ""
	}
	client.Close()
	return health.Version
}

// Package localdaemon finds, starts and stops the daemon on this computer.
package localdaemon

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	app "github.com/MartinAndreev/conduit/internal/app/localdaemon"
	"github.com/MartinAndreev/conduit/internal/buildinfo"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/shellenv"
	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
)

const (
	// complaintFile has only what the daemon says before its log is open and why it
	// ends. The log is daemon.log.
	complaintFile     = "daemon-start.log"
	maxComplaintBytes = 600
	workTimeout       = 2 * time.Second
)

// Host starts the daemon of one installation for one data folder.
type Host struct {
	Installation updates.Installation
	Paths        lock.Paths
	// Args come after `conduit`.
	Args []string
}

func (h Host) LogFile() string { return filepath.Join(h.Paths.DataDir, "daemon.log") }

func (h Host) Look(ctx context.Context) *app.Running {
	client, health, runs := daemonclient.DiscoverRunning(ctx, h.Paths.DescriptorFile)
	if !runs {
		return nil
	}
	defer client.Close()
	return &app.Running{
		Version:     health.Version,
		Development: buildinfo.IsDevelopmentVersion(health.Version),
		Work:        workOf(ctx, client),
		Stop:        h.stop,
	}
}

func workOf(ctx context.Context, client *daemonclient.Client) *app.Work {
	ctx, cancel := context.WithTimeout(ctx, workTimeout)
	defer cancel()
	work, err := client.WorkInProgress(ctx)
	if err != nil {
		return nil
	}
	return &app.Work{Agents: work.RunningTurns, Terminals: work.OpenTerminals}
}

func (h Host) stop(ctx context.Context) error {
	client, _, runs := daemonclient.DiscoverRunning(ctx, h.Paths.DescriptorFile)
	if !runs {
		return nil
	}
	defer client.Close()
	return client.Shutdown(ctx)
}

func (h Host) DataInUse(ctx context.Context) (bool, error) {
	release, taken, err := lock.TryAcquire(ctx, h.Paths.DataDir)
	if err != nil {
		return false, err
	}
	if !taken {
		return true, nil
	}
	return false, release()
}

func (h Host) Launch(ctx context.Context) (app.Started, error) {
	program := updatesinfra.DaemonProgram(h.Installation)
	if info, err := os.Stat(program); err != nil || !info.Mode().IsRegular() {
		return app.Started{}, app.ErrNoProgram
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return app.Started{}, err
	}
	complaints, err := os.OpenFile(filepath.Join(h.Paths.DataDir, complaintFile), os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return app.Started{}, err
	}
	defer complaints.Close()
	start := updatesinfra.DaemonStart{Args: h.Args, WorkDir: home}
	_, ended, err := updatesinfra.LaunchDaemon(h.Installation, start, environment(ctx, program), complaints)
	if err != nil {
		return app.Started{}, err
	}
	return app.Started{Ended: ended, Complaint: func() string { return lastOf(complaints.Name()) }}, nil
}

// environment is nil when the daemon can have the one of this process.
func environment(ctx context.Context, program string) []string {
	if !shellenv.Needed(runtime.GOOS, os.Getenv) {
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" && runtime.GOOS == "darwin" {
		shell = "/bin/zsh"
	}
	found, err := shellenv.Read(ctx, shell, program)
	if err != nil {
		slog.Warn("the daemon starts without the environment of the shell, so it may not find some programs", "error", err)
		return nil
	}
	return found
}

func lastOf(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	if info, err := file.Stat(); err == nil && info.Size() > maxComplaintBytes {
		_, _ = file.Seek(-maxComplaintBytes, io.SeekEnd)
	}
	data, _ := io.ReadAll(io.LimitReader(file, maxComplaintBytes))
	return string(bytes.ToValidUTF8(bytes.TrimSpace(data), nil))
}

var _ app.Host = Host{}

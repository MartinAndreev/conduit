package updatesinfra

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/updates"
)

const (
	// HelperCommand is the hidden command of `conduit` that ends an update.
	HelperCommand = "update-helper"
	// HelperReady is the line that the helper prints when it takes over.
	HelperReady = "ready"

	helperReadyTimeout = 60 * time.Second
	openTimeout        = 30 * time.Second
)

// StartHelper runs a copy of this program that waits for the daemon and the
// windows to end. A copy, because the installed one is about to be replaced. It
// returns when the helper has taken over, and an error means that it has not.
func (a Area) StartHelper(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if err := os.MkdirAll(a.path(areaToolFolder), 0o700); err != nil {
		return err
	}
	program := a.path(areaToolFolder, programName("conduit"))
	if err := copyFile(self, program); err != nil {
		return err
	}
	cmd := exec.Command(program, HelperCommand, a.Dir)
	cmd.Dir = os.TempDir()
	detach(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(out).ReadString('\n')
		answer <- strings.TrimSpace(line)
	}()
	ctx, cancel := context.WithTimeout(ctx, helperReadyTimeout)
	defer cancel()
	select {
	case line := <-answer:
		if line == HelperReady {
			return nil
		}
		err = fmt.Errorf("the helper did not take over: %.200s", line)
	case <-ctx.Done():
		err = errors.New("the helper did not answer")
	}
	return errors.Join(err, cmd.Process.Kill(), cmd.Wait())
}

// StartDaemon starts the daemon like it was started before.
func StartDaemon(i updates.Installation, start DaemonStart) (*os.Process, error) {
	process, _, err := LaunchDaemon(i, start, nil, nil)
	return process, err
}

// LaunchDaemon is StartDaemon for a caller that chooses the environment and wants to
// know when and why the daemon ends. Without an environment the daemon gets the one of
// this process. problems has to be a file, because the daemon lives longer than this
// process.
func LaunchDaemon(i updates.Installation, start DaemonStart, environment []string, problems *os.File) (*os.Process, <-chan error, error) {
	cmd := exec.Command(DaemonProgram(i), start.Args...)
	cmd.Env = environment
	if problems != nil {
		cmd.Stderr = problems
	}
	if info, err := os.Stat(start.WorkDir); err == nil && info.IsDir() {
		cmd.Dir = start.WorkDir
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	return cmd.Process, ended, nil
}

// OpenWindow starts the desktop window.
func OpenWindow(i updates.Installation) error {
	if i.Kind == updates.InstallMacApp {
		ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
		defer cancel()
		// Without -n the system could show the window of another copy instead.
		args := []string{"-n"}
		// The system starts the app with the usual home folder, but the window finds
		// the daemon through the one that the daemon has.
		me, err := user.Current()
		if home := os.Getenv("HOME"); err == nil && home != "" && home != me.HomeDir {
			args = append(args, "--env", "HOME="+home)
		}
		if out, err := exec.CommandContext(ctx, "/usr/bin/open", append(args, i.Root)...).CombinedOutput(); err != nil {
			return fmt.Errorf("open the app: %w: %.300s", err, out)
		}
		return nil
	}
	cmd := exec.Command(WindowProgram(i))
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

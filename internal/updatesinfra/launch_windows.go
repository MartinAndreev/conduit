//go:build windows

package updatesinfra

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/MartinAndreev/conduit/internal/updates"
	"golang.org/x/sys/windows"
)

// detach lets a program live on when this one and its terminal end. It keeps a
// console without a window, so git and the agents don't open one each.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
}

func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// RunInstead runs the installed `conduit` and ends this process with it. It
// returns only when that did not work.
func RunInstead(i updates.Installation, args []string) error {
	// The console sends Ctrl+C to both, and the new process decides what to do.
	signal.Ignore(os.Interrupt)
	cmd := exec.Command(DaemonProgram(i), args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if ended := (*exec.ExitError)(nil); err == nil || errors.As(err, &ended) {
		os.Exit(cmd.ProcessState.ExitCode())
	}
	return err
}

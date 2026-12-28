//go:build !windows

package updatesinfra

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/MartinAndreev/conduit/internal/updates"
)

// detach lets a program live on when this one and its terminal end.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func hideConsole(*exec.Cmd) {}

// RunInstead replaces this process with the installed `conduit`. It returns only
// when that did not work.
func RunInstead(i updates.Installation, args []string) error {
	program := DaemonProgram(i)
	return syscall.Exec(program, append([]string{program}, args...), os.Environ())
}

//go:build !windows

package shellenv

import (
	"os/exec"
	"syscall"
)

// ownGroup ends the programs of the start files together with the shell. Without a
// terminal of its own the shell also can't stop to ask something.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

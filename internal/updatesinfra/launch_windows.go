//go:build windows

package updatesinfra

import (
	"os/exec"
	"syscall"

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

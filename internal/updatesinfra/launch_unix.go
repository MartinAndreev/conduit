//go:build !windows

package updatesinfra

import (
	"os/exec"
	"syscall"
)

// detach lets a program live on when this one and its terminal end.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func hideConsole(*exec.Cmd) {}

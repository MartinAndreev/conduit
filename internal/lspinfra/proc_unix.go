//go:build unix

package lspinfra

import (
	"os/exec"
	"syscall"
)

func configureLSPCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateLSPProcess(cmd *exec.Cmd, pid int, force bool) {
	if pid <= 0 {
		return
	}
	if force {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
}

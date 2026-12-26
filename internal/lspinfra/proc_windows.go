//go:build windows

package lspinfra

import "os/exec"

func configureLSPCmd(_ *exec.Cmd) {}

func terminateLSPProcess(cmd *exec.Cmd, _ int, _ bool) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

//go:build linux

package awakeinfra

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type linuxInhibitor struct {
	mu           sync.Mutex
	binPath      string
	cmd          *exec.Cmd
	waitDone     chan struct{}
	active       bool
	keepScreenOn bool
}

func newPlatformInhibitor() Inhibitor {
	path, _ := exec.LookPath("systemd-inhibit")
	return &linuxInhibitor{binPath: path}
}

func (l *linuxInhibitor) Supported() bool     { return l.binPath != "" }
func (l *linuxInhibitor) BackendName() string { return "systemd-inhibit" }

func (l *linuxInhibitor) Apply(active bool, keepScreenOn bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !active {
		return l.stopLocked()
	}
	if l.binPath == "" {
		return fmt.Errorf("systemd-inhibit not found on PATH")
	}
	if l.active && l.keepScreenOn == keepScreenOn && l.isRunningLocked() {
		return nil
	}
	_ = l.stopLocked()

	what := "sleep"
	if keepScreenOn {
		what = "idle:sleep"
	}
	cmd := exec.Command(
		l.binPath,
		"--what="+what,
		"--who=Conduit",
		"--why=Conduit keep-computer-awake",
		"--mode=block",
		"sleep",
		"infinity",
	)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start systemd-inhibit: %w", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	l.cmd = cmd
	l.waitDone = done
	l.active = true
	l.keepScreenOn = keepScreenOn
	return nil
}

func (l *linuxInhibitor) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stopLocked()
}

func (l *linuxInhibitor) isRunningLocked() bool {
	if l.cmd == nil || l.waitDone == nil {
		return false
	}
	select {
	case <-l.waitDone:
		return false
	default:
		return true
	}
}

func (l *linuxInhibitor) stopLocked() error {
	l.active = false
	l.keepScreenOn = false
	if l.cmd == nil || l.cmd.Process == nil {
		l.cmd = nil
		l.waitDone = nil
		return nil
	}
	proc := l.cmd.Process
	done := l.waitDone
	l.cmd = nil
	l.waitDone = nil

	_ = proc.Signal(syscall.SIGTERM)
	select {
	case <-done:
		return nil
	case <-time.After(500 * time.Millisecond):
		_ = proc.Kill()
		<-done
		return nil
	}
}

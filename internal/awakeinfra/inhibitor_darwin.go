//go:build darwin

package awakeinfra

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

type darwinInhibitor struct {
	mu           sync.Mutex
	binPath      string
	cmd          *exec.Cmd
	waitDone     chan struct{}
	active       bool
	keepScreenOn bool
}

func newPlatformInhibitor() Inhibitor {
	path, _ := exec.LookPath("caffeinate")
	if path == "" {
		if _, err := os.Stat("/usr/bin/caffeinate"); err == nil {
			path = "/usr/bin/caffeinate"
		}
	}
	return &darwinInhibitor{binPath: path}
}

func (d *darwinInhibitor) Supported() bool     { return d.binPath != "" }
func (d *darwinInhibitor) BackendName() string { return "caffeinate" }

func (d *darwinInhibitor) Apply(active bool, keepScreenOn bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !active {
		return d.stopLocked()
	}
	if d.binPath == "" {
		return fmt.Errorf("caffeinate binary not found")
	}
	if d.active && d.keepScreenOn == keepScreenOn && d.isRunningLocked() {
		return nil
	}
	_ = d.stopLocked()

	// -w <pid> ensures macOS automatically exits caffeinate if the daemon dies
	// abruptly (even on SIGKILL), preventing orphaned sleep assertions.
	args := []string{"-i", "-w", strconv.Itoa(os.Getpid())}
	if keepScreenOn {
		args = []string{"-i", "-d", "-w", strconv.Itoa(os.Getpid())}
	}
	cmd := exec.Command(d.binPath, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start caffeinate: %w", err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	d.cmd = cmd
	d.waitDone = done
	d.active = true
	d.keepScreenOn = keepScreenOn
	return nil
}

func (d *darwinInhibitor) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stopLocked()
}

func (d *darwinInhibitor) isRunningLocked() bool {
	if d.cmd == nil || d.waitDone == nil {
		return false
	}
	select {
	case <-d.waitDone:
		return false
	default:
		return true
	}
}

func (d *darwinInhibitor) stopLocked() error {
	d.active = false
	d.keepScreenOn = false
	if d.cmd == nil || d.cmd.Process == nil {
		d.cmd = nil
		d.waitDone = nil
		return nil
	}
	proc := d.cmd.Process
	done := d.waitDone
	d.cmd = nil
	d.waitDone = nil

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

//go:build windows

package awakeinfra

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
)

const (
	esContinuous      uintptr = 0x80000000
	esSystemRequired  uintptr = 0x00000001
	esDisplayRequired uintptr = 0x00000002
)

type winReq struct {
	flags uintptr
	done  chan error
}

type windowsInhibitor struct {
	mu     sync.Mutex
	reqCh  chan winReq
	closed bool
}

func newPlatformInhibitor() Inhibitor {
	w := &windowsInhibitor{
		reqCh: make(chan winReq),
	}
	go w.loop()
	return w
}

func (w *windowsInhibitor) Supported() bool     { return true }
func (w *windowsInhibitor) BackendName() string { return "SetThreadExecutionState" }

func (w *windowsInhibitor) loop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	for req := range w.reqCh {
		ret, _, callErr := proc.Call(req.flags)
		if ret == 0 {
			req.done <- fmt.Errorf("SetThreadExecutionState failed: %w", callErr)
		} else {
			req.done <- nil
		}
	}
	_, _, _ = proc.Call(esContinuous)
}

func (w *windowsInhibitor) Apply(active bool, keepScreenOn bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	flags := esContinuous
	if active {
		flags |= esSystemRequired
		if keepScreenOn {
			flags |= esDisplayRequired
		}
	}
	done := make(chan error, 1)
	w.reqCh <- winReq{flags: flags, done: done}
	return <-done
}

func (w *windowsInhibitor) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	close(w.reqCh)
	return nil
}

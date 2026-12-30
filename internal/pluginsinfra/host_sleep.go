package pluginsinfra

import (
	"context"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	methodHandleEvent = "events.handle"
	eventTimeout      = 60 * time.Second
	// provedAfter is how long a process has to run before its earlier crashes
	// are forgotten. One that answers and then crashes again never gets there.
	provedAfter = time.Minute
)

// Sleep says that the process will start when there is work for it. It changes
// nothing while the process runs.
func (h *ProcessHost) Sleep() {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.proc == nil && h.state != plugins.StateStarting {
			h.state = plugins.StateSleeping
			h.stopping = false
			h.lastError = ""
		}
		return nil
	})
}

// worked ends one piece of work that was counted in working.
func (h *ProcessHost) worked() {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.working--
		h.usedAt = time.Now()
		return nil
	})
}

// StopIdle puts the process to sleep when it had no work for the given time,
// and reports whether it did. The decision and taking the process away are one
// step, so no call can get in between.
func (h *ProcessHost) StopIdle(ctx context.Context, after time.Duration) bool {
	var stopped stoppedProcess
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.state != plugins.StateRunning || h.working > 0 || time.Since(h.usedAt) < after {
			return nil
		}
		stopped = h.detachLocked()
		h.stopping = true
		h.state = plugins.StateSleeping
		h.autoRestartCount = 0
		return nil
	})
	if stopped.proc == nil {
		return false
	}
	_ = h.terminate(ctx, stopped, fmt.Errorf("%w: it had nothing to do", plugins.ErrPluginNotRunning))
	return true
}

// Proved forgets the earlier crashes after a piece of work that went well, when
// the process also runs for a while.
func (h *ProcessHost) Proved() {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.startedAt != nil && h.now().Sub(*h.startedAt) >= provedAfter {
			h.autoRestartCount = 0
		}
		return nil
	})
}

// HandleEvent gives one event to the process and waits until it is done with it.
func (h *ProcessHost) HandleEvent(ctx context.Context, event plugins.EventMessage) error {
	_, err := h.request(ctx, eventTimeout, methodHandleEvent, event)
	return err
}

// Note adds a line of Conduit to the log of the plugin.
func (h *ProcessHost) Note(line string) {
	var secrets *redactor
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		secrets = h.secrets
		return nil
	})
	h.appendStderr(secrets, "[conduit] "+line)
}

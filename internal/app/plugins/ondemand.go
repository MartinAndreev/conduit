package plugins

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

const (
	defaultIdleAfter = 5 * time.Minute
	idleChecks       = 10
)

// wakeUp is one start of a sleeping process. Everybody who needs it waits for it.
type wakeUp struct {
	done chan struct{}
	err  error
}

// withProcess runs use with the process of a plugin that is on. A process that
// starts on demand is woken first, and once more when it went to sleep before
// the call was sent.
func (s *Service) withProcess(ctx context.Context, pluginID string, use func(*pluginsinfra.ProcessHost, domain.Manifest) error) error {
	if err := s.awaitMove(ctx, pluginID); err != nil {
		return notStarted(err)
	}
	host, manifest, err := s.callable(pluginID)
	if err != nil {
		return err
	}
	if !manifest.StartsOnDemand() {
		return use(host, manifest)
	}
	for range 2 {
		if err := s.wake(ctx, pluginID); err != nil {
			return notStarted(err)
		}
		if host, manifest, err = s.callable(pluginID); err != nil {
			return err
		}
		err = use(host, manifest)
		if err == nil {
			host.Proved()
		}
		if !errors.Is(err, domain.ErrCallNotSent) {
			return err
		}
	}
	return err
}

func notStarted(err error) error {
	return &domain.CallError{Code: domain.CallUnavailable, Message: err.Error(), Cause: errors.Join(domain.ErrCallNotSent, err)}
}

// wake returns when the process of the plugin runs.
func (s *Service) wake(ctx context.Context, pluginID string) error {
	var call *wakeUp
	var first bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if call = s.waking[pluginID]; call == nil {
			call, first = &wakeUp{done: make(chan struct{})}, true
			s.waking[pluginID] = call
		}
		return nil
	})
	if first {
		finish := func(err error) {
			_ = lockscope.WithMutexLock(&s.mu, func() error {
				delete(s.waking, pluginID)
				return nil
			})
			call.err = err
			close(call.done)
		}
		if !s.background(func(ctx context.Context) { finish(s.startSleeping(ctx, pluginID)) }) {
			finish(errors.New("plugin service is shutting down"))
		}
	}
	select {
	case <-call.done:
		return call.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) startSleeping(ctx context.Context, pluginID string) error {
	host, manifest, err := s.callable(pluginID)
	if err != nil {
		return err
	}
	// A host is also stopped when it is new, or when its last start was refused,
	// for example because its folder could not be read. launch refuses what the
	// user stopped.
	start := (*pluginsinfra.ProcessHost).Resume
	switch state, _, _, _, lastErr, _, _, _, _ := host.RuntimeStatus(); state {
	case domain.StateRunning, domain.StateStarting:
		return nil
	case domain.StateCrashed, domain.StateDegraded:
		if host.AutoRestartCount() >= maxRestartsOf(manifest) {
			return fmt.Errorf("plugin %s crashed too often, start it again in Settings: %s", pluginID, lastErr)
		}
		start = (*pluginsinfra.ProcessHost).AutoRestart
	}
	detail := "started"
	if err = s.launch(ctx, pluginID, start); err != nil {
		detail = "crashed"
	}
	s.emit("plugin.updated", pluginID, detail)
	return err
}

// stopIdleProcesses puts processes without work to sleep until ctx ends.
func (s *Service) stopIdleProcesses(ctx context.Context) {
	ticker := time.NewTicker(s.idleAfter / idleChecks)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		hosts := map[string]*pluginsinfra.ProcessHost{}
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			for id, mp := range s.plugins {
				if mp.discovered.Manifest.StartsOnDemand() {
					hosts[id] = mp.host
				}
			}
			return nil
		})
		for id, host := range hosts {
			if host.StopIdle(ctx, s.idleAfter) {
				s.emit("plugin.updated", id, string(domain.StateSleeping))
			}
		}
	}
}

// offersTools reports whether the tools of the plugin work now or after a wake.
func offersTools(mp *managedPlugin) bool {
	state, _, _, _, _, _, _, _, _ := mp.host.RuntimeStatus()
	if state == domain.StateRunning {
		return true
	}
	if !mp.discovered.Manifest.StartsOnDemand() {
		return false
	}
	switch state {
	case domain.StateSleeping, domain.StateStarting:
		return true
	case domain.StateStopped:
		return !mp.stopped
	case domain.StateCrashed:
		return mp.host.AutoRestartCount() < maxRestartsOf(mp.discovered.Manifest)
	}
	return false
}

package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
)

// errHostReplaced reports files that changed without needing a new approval:
// the start has to use the host of the new manifest.
var errHostReplaced = errors.New("plugin was updated during its start")

// errFilesMoving reports an update that is replacing the files right now.
var errFilesMoving = errors.New("plugin is being updated")

// hostChange is the work that applyLocked leaves for after the lock.
type hostChange struct {
	stop  *pluginsinfra.ProcessHost
	start bool
}

// applyLocked makes the service follow the state of item on disk.
func (s *Service) applyLocked(item pluginsinfra.DiscoveredPlugin) hostChange {
	id := item.Manifest.ID
	decision := s.decideLocked(item)
	enabled := s.wantsEnabledLocked(item)
	existing, known := s.plugins[id]
	mp := &managedPlugin{discovered: item, enabled: enabled, decision: decision}
	if known {
		mp.stopped = existing.stopped
	}
	s.plugins[id] = mp
	s.registerCredentialLocked(mp)
	s.endPanelsLocked()

	runs := enabled && decision.MayRun()
	if known && existing.discovered.ContentHash == item.ContentHash && reflect.DeepEqual(existing.discovered.Manifest, item.Manifest) {
		mp.host = existing.host
		if !runs {
			return hostChange{stop: mp.host}
		}
		return hostChange{start: !existing.enabled || !existing.decision.MayRun()}
	}
	change := hostChange{start: runs}
	if known {
		change.stop = existing.host
	}
	mp.host = s.newHostLocked(item, change.stop)
	return change
}

// wantsEnabledLocked returns the choice of the user. Without one, plugins of
// Conduit and plugins that only bring content are on.
func (s *Service) wantsEnabledLocked(item pluginsinfra.DiscoveredPlugin) bool {
	if saved := s.records[item.Manifest.ID].Enabled; saved != nil {
		return *saved
	}
	return item.Source == domain.SourceBuiltin || item.Manifest.Execution == domain.LevelData
}

func (s *Service) stopReplaced(ctx context.Context, change hostChange) {
	if change.stop != nil {
		_ = change.stop.Stop(ctx)
	}
}

// newHostLocked keeps what is known about the tools of an MCP server.
func (s *Service) newHostLocked(item pluginsinfra.DiscoveredPlugin, previous *pluginsinfra.ProcessHost) *pluginsinfra.ProcessHost {
	var resolveSecret pluginsinfra.SecretResolver
	if s.creds != nil {
		resolveSecret = func(ctx context.Context, provider string) (string, error) {
			resolved, err := s.creds.ResolveSecret(ctx, provider)
			if err != nil {
				return "", err
			}
			return resolved.Secret, nil
		}
	}
	toolMemory := s.toolMemory[item.Manifest.ID]
	if toolMemory == nil {
		toolMemory = pluginsinfra.NewToolMemory()
		s.toolMemory[item.Manifest.ID] = toolMemory
	}
	var host *pluginsinfra.ProcessHost
	host = pluginsinfra.NewProcessHost(item.Manifest, pluginsinfra.HostOptions{
		BaseDir:       item.BaseDir,
		Previous:      previous,
		Launcher:      s.launcher,
		ResolveSecret: resolveSecret,
		ToolMemory:    toolMemory,
		Now:           s.now,
		OnCrash:       s.handleCrash,
		OnChange:      func(pluginID, detail string) { s.emit("plugin.updated", pluginID, detail) },
		LoadConnections: func(ctx context.Context, apply func(pluginsinfra.ConnectionChange)) {
			s.loadConnections(ctx, item.Manifest.ID, apply)
		},
		OnRequest: func(ctx context.Context, method domain.RequestMethod, params json.RawMessage) (any, error) {
			return s.answerRequest(ctx, item.Manifest.ID, host, method, params)
		},
		ExtraEnv: s.ownFolderVariable(item.Manifest),
		MayStart: func(ctx context.Context) error {
			if err := s.checkNotStopped(item.Manifest.ID); err != nil {
				return err
			}
			return s.checkStart(ctx, item.Manifest.ID, host)
		},
	})
	return host
}

// checkNotStopped refuses to start a process that the user stopped. Stop sets
// this first and ends the start after that, so no start gets through between.
func (s *Service) checkNotStopped(pluginID string) error {
	return lockscope.WithMutexLock(&s.mu, func() error {
		if mp := s.plugins[pluginID]; mp != nil && mp.stopped {
			return fmt.Errorf("plugin %s was stopped, start it again in Settings", pluginID)
		}
		return nil
	})
}

// awaitMove returns when no update replaces the files of the plugin.
func (s *Service) awaitMove(ctx context.Context, pluginID string) error {
	var done chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		done = s.moves[pluginID]
		return nil
	})
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// checkStart runs right before every process start. It reads the folder again,
// because the files can change at any time after the last scan.
func (s *Service) checkStart(ctx context.Context, pluginID string, host *pluginsinfra.ProcessHost) error {
	var current pluginsinfra.DiscoveredPlugin
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, err := s.startableLocked(pluginID, host)
		if err == nil {
			current = mp.discovered
		}
		return err
	}); err != nil {
		return err
	}
	item, err := reread(ctx, current)
	if err != nil {
		return err
	}

	defer s.followEditor()
	var change hostChange
	err = lockscope.WithMutexLock(&s.mu, func() error {
		if _, err := s.startableLocked(pluginID, host); err != nil {
			return err
		}
		change = s.applyLocked(item)
		mp := s.plugins[pluginID]
		if !mp.decision.MayRun() {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		if mp.host != host {
			return errHostReplaced
		}
		return nil
	})
	if change.stop != nil && change.stop != host {
		_ = change.stop.Stop(ctx)
	}
	if errors.Is(err, ErrPluginUntrusted) {
		s.saveWithdrawals()
		s.emit("plugin.updated", pluginID, "approval_required")
	}
	if err == nil && host.HasOutOfProcessRuntime() && s.dataDir != "" {
		err = os.MkdirAll(s.processFolder(pluginID), 0o700)
	}
	return err
}

// processFolder is where the process of a plugin keeps its files.
func (s *Service) processFolder(pluginID string) string {
	return filepath.Join(s.PluginDataDir(pluginID), "process")
}

func (s *Service) ownFolderVariable(m domain.Manifest) []string {
	if m.Backend == nil || s.dataDir == "" {
		return nil
	}
	return []string{"CONDUIT_PLUGIN_DATA=" + s.processFolder(m.ID)}
}

func (s *Service) startableLocked(pluginID string, host *pluginsinfra.ProcessHost) (*managedPlugin, error) {
	mp, ok := s.plugins[pluginID]
	switch {
	case s.closing:
		return nil, errors.New("plugin service is shutting down")
	case !ok:
		return nil, fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
	case mp.host != host:
		return nil, errHostReplaced
	case s.moves[pluginID] != nil:
		return nil, errFilesMoving
	case !mp.enabled:
		return nil, fmt.Errorf("plugin %s is disabled", pluginID)
	case !mp.decision.MayRun():
		return nil, fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
	}
	return mp, nil
}

// launch runs start on the current host, and again when the plugin was updated
// in the meantime. It waits for an update that is replacing the files.
func (s *Service) launch(ctx context.Context, pluginID string, start func(*pluginsinfra.ProcessHost, context.Context) error) error {
	var err error
	for range 3 {
		if err = s.awaitMove(ctx, pluginID); err != nil {
			return err
		}
		var host *pluginsinfra.ProcessHost
		if err = lockscope.WithMutexLock(&s.mu, func() error {
			mp, ok := s.plugins[pluginID]
			if !ok {
				return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
			}
			if _, err := s.startableLocked(pluginID, mp.host); err != nil {
				return err
			}
			host = mp.host
			return nil
		}); errors.Is(err, errFilesMoving) {
			continue
		} else if err != nil {
			return err
		}
		if err = s.checkNotStopped(pluginID); err != nil {
			return err
		}
		if err = start(host, ctx); !errors.Is(err, errHostReplaced) && !errors.Is(err, errFilesMoving) {
			return err
		}
	}
	return err
}

func (s *Service) startEnabled(ctx context.Context, pluginID string, start func(*pluginsinfra.ProcessHost, context.Context) error) (domain.RuntimeSnapshot, error) {
	snap, err := s.Get(pluginID)
	if err != nil || !snap.Enabled || !snap.Trusted {
		return snap, err
	}
	detail := "crashed"
	if err := s.launch(ctx, pluginID, start); err == nil {
		detail = "started"
	}
	s.emit("plugin.updated", pluginID, detail)
	return s.Get(pluginID)
}

// background runs work that the caller does not wait for. Shutdown does. It is
// false when the service closes and the work will not run.
func (s *Service) background(work func(ctx context.Context)) bool {
	var runs bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closing {
			return nil
		}
		runs = true
		s.workers.Go(func() { work(s.ctx) })
		return nil
	})
	return runs
}

func (s *Service) handleCrash(pluginID string, exitCode int, _ string) {
	s.emit("plugin.crashed", pluginID, fmt.Sprintf("exit=%d", exitCode))
	s.background(func(ctx context.Context) { s.recoverCrashed(ctx, pluginID) })
}

func (s *Service) recoverCrashed(ctx context.Context, pluginID string) {
	var host *pluginsinfra.ProcessHost
	var maxRestarts int
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		// A process on demand starts again with its next work.
		if !ok || !s.autoRestart || !mp.enabled || !mp.decision.MayRun() || mp.discovered.Manifest.StartsOnDemand() {
			return nil
		}
		host = mp.host
		maxRestarts = maxRestartsOf(mp.discovered.Manifest)
		return nil
	})
	if host == nil {
		return
	}
	autoRestarts := host.AutoRestartCount()
	if autoRestarts >= maxRestarts {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Duration(100*(autoRestarts+1)) * time.Millisecond):
	}

	// The user may have stopped, disabled or restarted the plugin during the wait.
	var unchanged bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		_, err := s.startableLocked(pluginID, host)
		unchanged = err == nil
		return nil
	})
	if state, _, _, _, _, _, _, _, _ := host.RuntimeStatus(); !unchanged || state != domain.StateCrashed {
		return
	}
	if err := s.launch(ctx, pluginID, (*pluginsinfra.ProcessHost).AutoRestart); err == nil {
		s.emit("plugin.recovered", pluginID, "running")
	}
}

func maxRestartsOf(m domain.Manifest) int {
	if m.Backend != nil && m.Backend.MaxRestarts > 0 {
		return m.Backend.MaxRestarts
	}
	return 3
}

package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
	"time"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	credDomain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/pluginsinfra"
	"github.com/MartinAndreev/conduit/internal/process"
)

// ErrPluginNotFound reports an unknown plugin identifier.
var ErrPluginNotFound = errors.New("plugin not found")

// ErrPluginUntrusted reports an attempt to enable or start an untrusted
// workspace plugin before explicit human trust approval.
var ErrPluginUntrusted = errors.New("workspace plugin must be explicitly trusted before enabling")

// Config configures the 3-layer plugin platform service.
type Config struct {
	UserPluginsDir string
	// StatePath persists non-secret enable/trust flags across daemon restarts
	// (e.g. ~/.conduit/plugins-state.json). Never stores secrets.
	StatePath   string
	Credentials *appcredentials.Service
	Launcher    process.Launcher
	PublishLive func(kind string, payload any)
	AutoRestart bool
	Now         func() time.Time
}

type persistedPluginState struct {
	Enabled *bool `json:"enabled,omitempty"`
	Trusted *bool `json:"trusted,omitempty"`
}

type managedPlugin struct {
	discovered pluginsinfra.DiscoveredPlugin
	enabled    bool
	host       *pluginsinfra.ProcessHost
}

// Service manages discovery, persistence of enable/trust state, isolation,
// crash recovery, and typed provider access across Conduit's 3-layer plugin platform.
type Service struct {
	userPluginsDir string
	statePath      string
	creds          *appcredentials.Service
	launcher       process.Launcher
	publishLive    func(kind string, payload any)
	autoRestart    bool
	now            func() time.Time

	mu              sync.Mutex
	plugins         map[string]*managedPlugin
	builtinGitHosts map[string]domain.GitHostProvider
	builtinPMs      map[string]domain.PMProvider
	persisted       map[string]persistedPluginState
	warnings        []string
	closing         bool
}

// NewService constructs the plugin platform service, loads persisted
// enable/trust choices (if configured), and performs initial discovery.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	launcher := cfg.Launcher
	if launcher == nil {
		launcher = process.ExecLauncher{}
	}
	s := &Service{
		userPluginsDir: cfg.UserPluginsDir,
		statePath:      cfg.StatePath,
		creds:          cfg.Credentials,
		launcher:       launcher,
		publishLive:    cfg.PublishLive,
		autoRestart:    cfg.AutoRestart,
		now:            nowFn,
		plugins:         make(map[string]*managedPlugin),
		builtinGitHosts: make(map[string]domain.GitHostProvider),
		builtinPMs:      make(map[string]domain.PMProvider),
		persisted:       make(map[string]persistedPluginState),
	}
	s.loadPersistedState()
	_, _ = s.Reload(context.Background(), "")
	return s
}

// ReloadResult summarizes a manifest discovery pass.
type ReloadResult struct {
	Plugins  []domain.RuntimeSnapshot `json:"plugins"`
	Warnings []string                 `json:"warnings,omitempty"`
}

// Reload scans built-in descriptors, `~/.conduit/plugins/*/plugin.json`, and
// optionally `<workspaceRoot>/.conduit/plugins/*/plugin.json`.
// Updated manifests rebuild their isolated ProcessHost; removed non-builtin
// plugins are cleanly stopped and evicted.
func (s *Service) Reload(ctx context.Context, workspaceRoot string) (ReloadResult, error) {
	discovered := pluginsinfra.BuiltinManifests()
	var warnings []string

	if s.userPluginsDir != "" {
		userFound, userWarns := pluginsinfra.DiscoverDir(s.userPluginsDir, domain.SourceUserDir, true)
		discovered = append(discovered, userFound...)
		warnings = append(warnings, userWarns...)
	}
	if workspaceRoot != "" {
		wsDir := filepath.Join(workspaceRoot, ".conduit", "plugins")
		wsFound, wsWarns := pluginsinfra.DiscoverDir(wsDir, domain.SourceWorkspace, false)
		discovered = append(discovered, wsFound...)
		warnings = append(warnings, wsWarns...)
	}

	seen := make(map[string]bool, len(discovered))
	var toStop []*pluginsinfra.ProcessHost
	var toStart []*pluginsinfra.ProcessHost

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, item := range discovered {
			id := item.Manifest.ID
			// Never allow a lower-trust source (workspace/user_dir) to hijack a built-in
			// or higher-precedence plugin ID during manifest scanning!
			if seen[id] {
				warnings = append(warnings, fmt.Sprintf("ignored colliding %s plugin %q: id already owned by a higher-precedence source", item.Source, id))
				continue
			}
			if existing, ok := s.plugins[id]; ok {
				if existing.discovered.Source != item.Source || existing.discovered.BaseDir != item.BaseDir {
					warnings = append(warnings, fmt.Sprintf("ignored colliding %s plugin %q: conflicts with existing %s plugin", item.Source, id, existing.discovered.Source))
					continue
				}
				seen[id] = true
				changed := !reflect.DeepEqual(existing.discovered.Manifest, item.Manifest)
				item.Trusted = existing.discovered.Trusted
				existing.discovered = item
				if changed {
					// If a workspace or user-dir plugin manifest changes on disk, require
					// explicit re-trust before running updated code or newly requested capabilities.
					if item.Source == domain.SourceWorkspace || item.Source == domain.SourceUserDir {
						existing.discovered.Trusted = false
						existing.enabled = false
					}
					oldHost := existing.host
					newHost := s.newHost(existing.discovered)
					existing.host = newHost
					toStop = append(toStop, oldHost)
					if existing.enabled && existing.discovered.Trusted {
						toStart = append(toStart, newHost)
					}
				}
				continue
			}
			seen[id] = true
			if saved, ok := s.persisted[id]; ok && saved.Trusted != nil {
				if item.Source == domain.SourceWorkspace || item.Source == domain.SourceUserDir {
					item.Trusted = *saved.Trusted
				}
			}

			enabled := item.Trusted && item.Source == domain.SourceBuiltin
			if saved, ok := s.persisted[id]; ok && saved.Enabled != nil {
				enabled = *saved.Enabled && item.Trusted
			}
			mp := &managedPlugin{
				discovered: item,
				enabled:    enabled,
				host:       s.newHost(item),
			}
			if enabled && !mp.host.HasOutOfProcessRuntime() {
				toStart = append(toStart, mp.host)
			}
			s.plugins[id] = mp
			if s.creds != nil && item.Manifest.Backend != nil && item.Manifest.Backend.CredentialProvider != "" {
				s.creds.RegisterProvider(credDomain.ProviderSpec{
					ID:          item.Manifest.Backend.CredentialProvider,
					Label:       item.Manifest.Name,
					Description: item.Manifest.Description,
				})
			}
		}
		for id, mp := range s.plugins {
			if seen[id] || mp.discovered.Source == domain.SourceBuiltin {
				continue
			}
			if mp.discovered.Source == domain.SourceWorkspace && workspaceRoot == "" {
				continue
			}
			toStop = append(toStop, mp.host)
			delete(s.plugins, id)
		}
		s.warnings = warnings
		return nil
	})

	for _, h := range toStop {
		_ = h.Stop(ctx)
	}
	for _, h := range toStart {
		_ = h.Start(ctx)
	}

	return ReloadResult{
		Plugins:  s.List(),
		Warnings: warnings,
	}, nil
}

// RegisterDiscovered adds a validated plugin directly (primarily for tests or dynamic installs).
func (s *Service) RegisterDiscovered(item pluginsinfra.DiscoveredPlugin, enabled bool, extraEnv ...string) (domain.RuntimeSnapshot, error) {
	if err := rules.ValidateManifest(item.Manifest); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	var snap domain.RuntimeSnapshot
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		mp := &managedPlugin{
			discovered: item,
			enabled:    enabled && item.Trusted,
			host:       s.newHost(item, extraEnv...),
		}
		s.plugins[item.Manifest.ID] = mp
		snap = s.snapshotOf(mp)
		return nil
	})
	if s.creds != nil && item.Manifest.Backend != nil && item.Manifest.Backend.CredentialProvider != "" {
		s.creds.RegisterProvider(credDomain.ProviderSpec{
			ID:          item.Manifest.Backend.CredentialProvider,
			Label:       item.Manifest.Name,
			Description: item.Manifest.Description,
		})
	}
	return snap, nil
}

// List returns redacted runtime snapshots for all discovered plugins.
func (s *Service) List() []domain.RuntimeSnapshot {
	var out []domain.RuntimeSnapshot
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = make([]domain.RuntimeSnapshot, 0, len(s.plugins))
		for _, mp := range s.plugins {
			out = append(out, s.snapshotOf(mp))
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Warnings returns any manifest validation warnings from the most recent discovery pass.
func (s *Service) Warnings() []string {
	var out []string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = append([]string(nil), s.warnings...)
		return nil
	})
	return out
}

// Get returns the runtime snapshot for a single plugin.
func (s *Service) Get(pluginID string) (domain.RuntimeSnapshot, error) {
	var snap domain.RuntimeSnapshot
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		snap = s.snapshotOf(mp)
		return nil
	})
	return snap, err
}

// Trust explicitly marks a workspace plugin as trusted by the human user and
// persists that decision to disk. Trusting does not automatically execute it.
func (s *Service) Trust(pluginID string) (domain.RuntimeSnapshot, error) {
	var snap domain.RuntimeSnapshot
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		mp.discovered.Trusted = true
		s.recordPersistedLocked(pluginID, mp.enabled, true)
		snap = s.snapshotOf(mp)
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.savePersistedState()
	s.emit("plugin.updated", pluginID, "trusted")
	return snap, nil
}

// SetEnabled enables or disables a plugin, persisting the choice across restarts.
// Untrusted workspace plugins cannot be enabled until explicitly trusted via Trust().
func (s *Service) SetEnabled(ctx context.Context, pluginID string, enabled bool) (domain.RuntimeSnapshot, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if enabled && !mp.discovered.Trusted {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		mp.enabled = enabled
		s.recordPersistedLocked(pluginID, enabled, mp.discovered.Trusted)
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.savePersistedState()

	if enabled {
		if err := host.Start(ctx); err != nil {
			s.emit("plugin.updated", pluginID, "crashed")
			return s.Get(pluginID)
		}
	} else {
		_ = host.Stop(ctx)
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.updated", pluginID, string(snap.State))
	}
	return snap, err
}

// Start starts a trusted plugin's isolated runtime host.
func (s *Service) Start(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if !mp.discovered.Trusted {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		mp.enabled = true
		s.recordPersistedLocked(pluginID, true, mp.discovered.Trusted)
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.savePersistedState()

	if err := host.Start(ctx); err != nil {
		snap, _ := s.Get(pluginID)
		return snap, err
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.updated", pluginID, string(snap.State))
	}
	return snap, err
}

// Stop stops a plugin's isolated runtime host cleanly.
func (s *Service) Stop(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}

	if err := host.Stop(ctx); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.updated", pluginID, string(snap.State))
	}
	return snap, err
}

// Restart restarts an isolated plugin host (resets automatic crash-recovery budget).
func (s *Service) Restart(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if !mp.discovered.Trusted {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		mp.enabled = true
		s.recordPersistedLocked(pluginID, true, mp.discovered.Trusted)
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	s.savePersistedState()

	if err := host.Restart(ctx); err != nil {
		snap, _ := s.Get(pluginID)
		return snap, err
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.recovered", pluginID, string(snap.State))
	}
	return snap, err
}

// HealthCheck probes an active plugin and returns the refreshed runtime snapshot.
func (s *Service) HealthCheck(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		host = mp.host
		return nil
	})
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}

	if _, err := host.HealthCheck(ctx); err != nil {
		snap, _ := s.Get(pluginID)
		return snap, err
	}
	return s.Get(pluginID)
}

// RegisterBuiltinPM binds an official built-in PMProvider implementation
// (e.g. conduit.linear, conduit.speckit, conduit.jira, conduit.clickup) so
// callers of PMProvider receive a live provider rather than an unstarted RPC stub.
func (s *Service) RegisterBuiltinPM(pluginID string, provider domain.PMProvider) {
	if pluginID == "" || provider == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.builtinPMs[pluginID] = provider
		return nil
	})
}

// PMProvider returns a typed PMProvider bound to either a registered official
// built-in provider or pluginID's isolated process host.
func (s *Service) PMProvider(pluginID string) (domain.PMProvider, error) {
	var builtin domain.PMProvider
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if mp.discovered.Manifest.Backend == nil {
			return fmt.Errorf("plugin %s does not declare a backend layer", pluginID)
		}
		hasCap := false
		for _, capName := range mp.discovered.Manifest.Backend.Capabilities {
			if capName == domain.CapabilityPM {
				hasCap = true
				break
			}
		}
		if !hasCap {
			return fmt.Errorf("plugin %s does not declare capability %s", pluginID, domain.CapabilityPM)
		}
		if !mp.enabled {
			return fmt.Errorf("plugin %s is disabled", pluginID)
		}
		if p, ok := s.builtinPMs[pluginID]; ok && !mp.host.HasOutOfProcessRuntime() {
			builtin = p
			return nil
		}
		host = mp.host
		return nil
	})
	if err != nil {
		return nil, err
	}
	if builtin != nil {
		return builtin, nil
	}
	return pluginsinfra.NewRPCProvider(host), nil
}

// RegisterBuiltinGitHost binds an official in-process GitHostProvider
// implementation (e.g. conduit.github or conduit.gitlab) so callers of
// GitHostProvider receive a live provider rather than an unstarted RPC stub.
func (s *Service) RegisterBuiltinGitHost(pluginID string, provider domain.GitHostProvider) {
	if pluginID == "" || provider == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.builtinGitHosts[pluginID] = provider
		return nil
	})
}

// GitHostProvider returns a typed GitHostProvider bound to either a registered
// official built-in provider or pluginID's isolated process host.
func (s *Service) GitHostProvider(pluginID string) (domain.GitHostProvider, error) {
	var builtin domain.GitHostProvider
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if mp.discovered.Manifest.Backend == nil {
			return fmt.Errorf("plugin %s does not declare a backend layer", pluginID)
		}
		hasCap := false
		for _, capName := range mp.discovered.Manifest.Backend.Capabilities {
			if capName == domain.CapabilityGitHost {
				hasCap = true
				break
			}
		}
		if !hasCap {
			return fmt.Errorf("plugin %s does not declare capability %s", pluginID, domain.CapabilityGitHost)
		}
		if !mp.enabled {
			return fmt.Errorf("plugin %s is disabled", pluginID)
		}
		if p, ok := s.builtinGitHosts[pluginID]; ok && !mp.host.HasOutOfProcessRuntime() {
			builtin = p
			return nil
		}
		host = mp.host
		return nil
	})
	if err != nil {
		return nil, err
	}
	if builtin != nil {
		return builtin, nil
	}
	return pluginsinfra.NewRPCProvider(host), nil
}

// Shutdown cleanly stops all isolated plugin child processes during daemon teardown.
func (s *Service) Shutdown(ctx context.Context) error {
	var hosts []*pluginsinfra.ProcessHost
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.closing = true
		hosts = make([]*pluginsinfra.ProcessHost, 0, len(s.plugins))
		for _, mp := range s.plugins {
			hosts = append(hosts, mp.host)
		}
		return nil
	})

	var errs []error
	for _, host := range hosts {
		if err := host.Stop(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) hostForCapability(pluginID string, want domain.ProviderCapability) (*pluginsinfra.ProcessHost, error) {
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if mp.discovered.Manifest.Backend == nil {
			return fmt.Errorf("plugin %s does not declare a backend layer", pluginID)
		}
		for _, capName := range mp.discovered.Manifest.Backend.Capabilities {
			if capName == want {
				host = mp.host
				return nil
			}
		}
		return fmt.Errorf("plugin %s does not declare capability %s", pluginID, want)
	})
	return host, err
}

func (s *Service) newHost(item pluginsinfra.DiscoveredPlugin, extraEnv ...string) *pluginsinfra.ProcessHost {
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
	return pluginsinfra.NewProcessHost(item.Manifest, pluginsinfra.HostOptions{
		BaseDir:       item.BaseDir,
		Launcher:      s.launcher,
		ResolveSecret: resolveSecret,
		ExtraEnv:      extraEnv,
		Now:           s.now,
		OnCrash:       s.handleCrash,
	})
}

func (s *Service) handleCrash(pluginID string, exitCode int, _ string) {
	s.emit("plugin.crashed", pluginID, fmt.Sprintf("exit=%d", exitCode))

	var host *pluginsinfra.ProcessHost
	var maxRestarts int
	var shouldRecover bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closing || !s.autoRestart {
			return nil
		}
		mp, ok := s.plugins[pluginID]
		if !ok || !mp.enabled || !mp.discovered.Trusted {
			return nil
		}
		host = mp.host
		maxRestarts = 3
		if mp.discovered.Manifest.Backend != nil && mp.discovered.Manifest.Backend.MaxRestarts > 0 {
			maxRestarts = mp.discovered.Manifest.Backend.MaxRestarts
		}
		shouldRecover = true
		return nil
	})
	if !shouldRecover || host == nil {
		return
	}

	autoRestarts := host.AutoRestartCount()
	if autoRestarts >= maxRestarts {
		return
	}
	backoff := time.Duration(100*(autoRestarts+1)) * time.Millisecond
	time.Sleep(backoff)

	var stillAllowed bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closing {
			return nil
		}
		mp, ok := s.plugins[pluginID]
		// Re-check enabled, trusted, and current host identity after backoff so
		// an explicit user disable/stop during sleep is never undone!
		if ok && mp.enabled && mp.discovered.Trusted && mp.host == host {
			stillAllowed = true
		}
		return nil
	})
	if !stillAllowed {
		return
	}
	if err := host.AutoRestart(context.Background()); err == nil {
		s.emit("plugin.recovered", pluginID, "running")
	}
}

func (s *Service) snapshotOf(mp *managedPlugin) domain.RuntimeSnapshot {
	state, pid, restarts, exitCode, lastErr, healthMS, healthyAt, startedAt, stderrTail := mp.host.RuntimeStatus()
	if !mp.enabled && (state == domain.StateStopped || state == domain.StateReady) {
		state = domain.StateDisabled
	}
	maxRestarts := 3
	if mp.discovered.Manifest.Backend != nil && mp.discovered.Manifest.Backend.MaxRestarts > 0 {
		maxRestarts = mp.discovered.Manifest.Backend.MaxRestarts
	}
	return domain.RuntimeSnapshot{
		ID:            mp.discovered.Manifest.ID,
		Name:          mp.discovered.Manifest.Name,
		Version:       mp.discovered.Manifest.Version,
		Description:   mp.discovered.Manifest.Description,
		Author:        mp.discovered.Manifest.Author,
		Source:        mp.discovered.Source,
		ManifestPath:  mp.discovered.ManifestPath,
		Builtin:       mp.discovered.Manifest.Builtin,
		Enabled:       mp.enabled,
		Trusted:       mp.discovered.Trusted,
		State:         state,
		Layers:        rules.SummarizeLayers(mp.discovered.Manifest),
		PID:           pid,
		RestartCount:  restarts,
		MaxRestarts:   maxRestarts,
		LastExitCode:  exitCode,
		LastError:     lastErr,
		LastHealthMS:  healthMS,
		LastHealthyAt: healthyAt,
		StartedAt:     startedAt,
		StderrTail:    stderrTail,
		Manifest:      mp.discovered.Manifest,
	}
}

func (s *Service) recordPersistedLocked(pluginID string, enabled, trusted bool) {
	e := enabled
	t := trusted
	s.persisted[pluginID] = persistedPluginState{Enabled: &e, Trusted: &t}
}

func (s *Service) loadPersistedState() {
	if s.statePath == "" {
		return
	}
	raw, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var parsed map[string]persistedPluginState
	if json.Unmarshal(raw, &parsed) != nil || parsed == nil {
		return
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.persisted = parsed
		return nil
	})
}

func (s *Service) savePersistedState() {
	if s.statePath == "" {
		return
	}
	var snapshot map[string]persistedPluginState
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		snapshot = make(map[string]persistedPluginState, len(s.persisted))
		for k, v := range s.persisted {
			snapshot[k] = v
		}
		return nil
	})
	raw, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0o700); err != nil {
		return
	}
	tmpPath := s.statePath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmpPath, s.statePath)
}

func (s *Service) emit(kind, pluginID, detail string) {
	if s.publishLive == nil {
		return
	}
	s.publishLive(kind, map[string]any{
		"plugin_id": pluginID,
		"detail":    detail,
	})
}

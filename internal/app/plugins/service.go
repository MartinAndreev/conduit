// Package plugins finds plugins, keeps the approvals of the user and runs the
// processes of the plugins that are approved and enabled.
package plugins

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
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

// Config configures the plugin platform service.
type Config struct {
	UserPluginsDir string
	// StatePath keeps the enabled choices and the approvals across daemon restarts
	// (e.g. ~/.conduit/plugins-state.json). Never stores secrets.
	StatePath string
	// DataDir has one folder for the own data of each plugin (see PluginDataDir).
	DataDir string
	// Repositories is the installer's access to git. Nil uses the system git.
	Repositories Repositories
	// AllowLocalRepositories accepts a folder as the address of a repository.
	AllowLocalRepositories bool

	Credentials *appcredentials.Service
	Launcher    process.Launcher
	PublishLive func(kind string, payload any)
	// PublishTransient reaches only the windows that are connected now.
	PublishTransient func(kind string, payload any)
	// IdleAfter is how long a process that starts on demand stays without work.
	IdleAfter time.Duration
	// OnEditorChange runs after the languages or language servers in use change.
	OnEditorChange func()
	AutoRestart    bool
	Now            func() time.Time
}

type managedPlugin struct {
	discovered pluginsinfra.DiscoveredPlugin
	// enabled is what the user wants. The plugin also needs decision to run.
	enabled  bool
	decision domain.ApprovalDecision
	host     *pluginsinfra.ProcessHost
	// moving is set while an update replaces the files.
	moving bool
	// stopped: the user stopped the process, so only the user starts it again.
	stopped bool
}

// Service manages discovery, approvals, isolation, crash recovery, and typed
// provider access of plugins.
type Service struct {
	userPluginsDir string
	statePath      string
	creds          *appcredentials.Service
	launcher       process.Launcher
	publishLive    func(kind string, payload any)

	publishTransient func(kind string, payload any)
	idleAfter        time.Duration
	// connected closes when conduit is set.
	connected chan struct{}

	onEditorChange func()
	autoRestart    bool
	now            func() time.Time

	area         pluginsinfra.InstallArea
	repositories Repositories
	allowLocal   bool
	dataDir      string
	devInterval  time.Duration

	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	// discovered closes after the first scan, which runs in the background.
	discovered chan struct{}

	// reloadMu keeps the scan and the use of its result together. saveMu orders
	// writes of the state file. Both are taken before mu.
	// The installer holds reloadMu while it moves folders, so no scan runs then.
	reloadMu sync.Mutex
	saveMu   sync.Mutex

	mu              sync.Mutex
	plugins         map[string]*managedPlugin
	builtinGitHosts map[string]domain.GitHostProvider
	builtinPMs      map[string]domain.PMProvider
	records         map[string]pluginRecord
	toolMemory      map[string]*pluginsinfra.ToolMemory
	staged          map[string]*stagedInstall
	waiting         map[string]domain.InstallPreview
	development     map[string]*developmentLink
	unsaved         bool
	stateUnreadable bool
	stateWarning    string
	warnings        []string
	closing         bool
	// editorState is what followEditor saw last.
	editorState string
	// connectionRevision grows with every change of a connection.
	connectionRevision uint64
	// savedRevision is the connectionRevision that is in the file.
	savedRevision uint64
	// connectionsMu keeps a change of a connection together with its save and its
	// way back. It is taken before saveMu and mu.
	connectionsMu sync.Mutex
	panelSessions map[string]*panelSession

	storage      *pluginsinfra.PluginStorage
	panelBundles panelBundleCache
	projectReads chan struct{}

	conduit Conduit
	waking  map[string]*wakeUp
	queues  map[string]*eventQueue
	usage   map[string]*requestUsage
	// moves has an open channel for each plugin whose files are being replaced.
	moves map[string]chan struct{}
	// startPatience is how long an event waits for a process that does not run.
	startPatience time.Duration
}

// NewService constructs the service and reads the saved choices. It returns
// before the plugin folders are read: they and the processes of the plugins
// can be slow, and the daemon does not wait for them.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	launcher := cfg.Launcher
	if launcher == nil {
		launcher = process.ExecLauncher{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		userPluginsDir:  cfg.UserPluginsDir,
		statePath:       cfg.StatePath,
		creds:           cfg.Credentials,
		launcher:        launcher,
		publishLive:     cfg.PublishLive,
		onEditorChange:  cfg.OnEditorChange,
		autoRestart:     cfg.AutoRestart,
		now:             nowFn,
		area:            pluginsinfra.InstallArea{PluginsDir: cfg.UserPluginsDir},
		repositories:    cfg.Repositories,
		allowLocal:      cfg.AllowLocalRepositories,
		dataDir:         cfg.DataDir,
		devInterval:     defaultDevInterval,
		staged:          make(map[string]*stagedInstall),
		waiting:         make(map[string]domain.InstallPreview),
		development:     make(map[string]*developmentLink),
		ctx:             ctx,
		cancel:          cancel,
		discovered:      make(chan struct{}),
		plugins:         make(map[string]*managedPlugin),
		builtinGitHosts: make(map[string]domain.GitHostProvider),
		builtinPMs:      make(map[string]domain.PMProvider),
		records:         make(map[string]pluginRecord),
		toolMemory:      make(map[string]*pluginsinfra.ToolMemory),
		panelSessions:   make(map[string]*panelSession),
		projectReads:    make(chan struct{}, maxProjectReads),

		publishTransient: cfg.PublishTransient,
		idleAfter:        cmp.Or(cfg.IdleAfter, defaultIdleAfter),
		connected:        make(chan struct{}),
		waking:           make(map[string]*wakeUp),
		queues:           make(map[string]*eventQueue),
		usage:            make(map[string]*requestUsage),
		moves:            make(map[string]chan struct{}),
		startPatience:    defaultStartPatience,
	}
	if cfg.DataDir != "" {
		s.storage = pluginsinfra.NewPluginStorage(func(pluginID string) string {
			return filepath.Join(s.PluginDataDir(pluginID), "panel-storage.json")
		})
	}
	if s.repositories == nil {
		s.repositories = pluginsinfra.GitSource{WorkDir: s.area.WorkDir(), AllowLocal: cfg.AllowLocalRepositories}
	}
	s.loadState()
	s.useDiscovered(ctx, pluginsinfra.BuiltinManifests(), nil, "")
	s.background(func(ctx context.Context) {
		defer close(s.discovered)
		s.recoverInstalls(ctx)
		if err := s.scan(ctx, ""); err == nil {
			s.dropUnusedNext()
			s.watchLinked()
			s.emit("plugin.updated", "", "discovered")
		}
	})
	s.background(s.stopIdleProcesses)
	return s
}

// ReloadResult summarizes a manifest discovery pass.
type ReloadResult struct {
	Plugins  []domain.RuntimeSnapshot `json:"plugins"`
	Warnings []string                 `json:"warnings,omitempty"`
}

// Reload scans built-in descriptors, `~/.conduit/plugins/*/plugin.json`, and
// optionally `<workspaceRoot>/.conduit/plugins/*/plugin.json`. Changed plugins
// get a new process, removed ones stop. Processes start in the background.
func (s *Service) Reload(ctx context.Context, workspaceRoot string) (ReloadResult, error) {
	<-s.discovered
	if err := s.scan(ctx, workspaceRoot); err != nil {
		return ReloadResult{}, err
	}
	return ReloadResult{Plugins: s.List(), Warnings: s.Warnings()}, nil
}

func (s *Service) scan(ctx context.Context, workspaceRoot string) error {
	return lockscope.WithMutexLock(&s.reloadMu, func() error {
		discovered := pluginsinfra.BuiltinManifests()
		linked, warnings := s.readLinked(ctx)
		discovered = append(discovered, linked...)
		userFound, userWarns := pluginsinfra.DiscoverDir(ctx, s.userPluginsDir, domain.SourceUserDir)
		discovered = append(discovered, userFound...)
		warnings = append(warnings, userWarns...)
		if workspaceRoot != "" {
			wsDir := filepath.Join(workspaceRoot, ".conduit", "plugins")
			wsFound, wsWarns := pluginsinfra.DiscoverDir(ctx, wsDir, domain.SourceWorkspace)
			discovered = append(discovered, wsFound...)
			warnings = append(warnings, wsWarns...)
		}
		// A cancelled scan did not see every plugin, so it must not remove any.
		if err := ctx.Err(); err != nil {
			return err
		}
		s.useDiscovered(ctx, discovered, warnings, workspaceRoot)
		return nil
	})
}

// useDiscovered replaces the known plugins with the result of a scan.
func (s *Service) useDiscovered(ctx context.Context, discovered []pluginsinfra.DiscoveredPlugin, warnings []string, workspaceRoot string) {
	seen := make(map[string]bool, len(discovered))
	var toStop []*pluginsinfra.ProcessHost
	var toStart []string

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, item := range discovered {
			id := item.Manifest.ID
			// Never allow a lower-trust source (workspace/user_dir) to hijack a built-in
			// or higher-precedence plugin ID during manifest scanning!
			if seen[id] {
				warnings = append(warnings, fmt.Sprintf("ignored colliding %s plugin %q: id already owned by a higher-precedence source", item.Source, id))
				continue
			}
			if existing, ok := s.plugins[id]; ok && (existing.discovered.Source != item.Source || existing.discovered.BaseDir != item.BaseDir) {
				warnings = append(warnings, fmt.Sprintf("ignored colliding %s plugin %q: conflicts with existing %s plugin", item.Source, id, existing.discovered.Source))
				continue
			}
			seen[id] = true
			change := s.applyLocked(item)
			if change.stop != nil {
				toStop = append(toStop, change.stop)
			}
			if change.start {
				toStart = append(toStart, id)
			}
		}
		for id, mp := range s.plugins {
			if seen[id] || mp.discovered.Source == domain.SourceBuiltin {
				continue
			}
			if mp.discovered.Source == domain.SourceWorkspace && workspaceRoot == "" {
				continue
			}
			// An author saves broken files all the time. The last good version stays.
			if mp.discovered.Source == domain.SourceDev && s.development[id] != nil {
				continue
			}
			toStop = append(toStop, mp.host)
			delete(s.plugins, id)
		}
		s.endPanelsLocked()
		s.warnings = warnings
		return nil
	})

	for _, h := range toStop {
		_ = h.Stop(ctx)
	}
	s.saveWithdrawals()
	s.followEditor()
	for _, id := range toStart {
		s.startDiscovered(ctx, id)
	}
}

// startDiscovered starts a plugin without an action of a person.
func (s *Service) startDiscovered(ctx context.Context, pluginID string) {
	var host *pluginsinfra.ProcessHost
	var onDemand bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp, ok := s.plugins[pluginID]; ok && !mp.stopped {
			host, onDemand = mp.host, mp.discovered.Manifest.StartsOnDemand()
		}
		return nil
	})
	switch {
	case host == nil:
	case onDemand:
		host.Sleep()
	case host.HasOutOfProcessRuntime():
		s.background(func(ctx context.Context) { _, _ = s.startEnabled(ctx, pluginID, (*pluginsinfra.ProcessHost).Resume) })
	default:
		_ = host.Start(ctx)
	}
}

// find returns a plugin. For an unknown one it waits for the first scan.
func (s *Service) find(pluginID string) (pluginsinfra.DiscoveredPlugin, error) {
	var item pluginsinfra.DiscoveredPlugin
	lookup := func() bool {
		var found bool
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			if mp, ok := s.plugins[pluginID]; ok {
				item, found = mp.discovered, true
			}
			return nil
		})
		return found
	}
	if lookup() {
		return item, nil
	}
	<-s.discovered
	if lookup() {
		return item, nil
	}
	return item, fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
}

// List returns redacted runtime snapshots for all discovered plugins.
func (s *Service) List() []domain.RuntimeSnapshot {
	<-s.discovered
	var out []domain.RuntimeSnapshot
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = make([]domain.RuntimeSnapshot, 0, len(s.plugins))
		for _, mp := range s.plugins {
			out = append(out, s.snapshotLocked(mp))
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

// Warnings returns what the last scan and the state file had to report.
func (s *Service) Warnings() []string {
	<-s.discovered
	var out []string
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		out = slices.Clone(s.warnings)
		if s.stateWarning != "" {
			out = append(out, s.stateWarning)
		}
		return nil
	})
	return out
}

// Get returns the runtime snapshot for a single plugin.
func (s *Service) Get(pluginID string) (domain.RuntimeSnapshot, error) {
	if _, err := s.find(pluginID); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	var snap domain.RuntimeSnapshot
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		snap = s.snapshotLocked(mp)
		return nil
	})
	return snap, err
}

// setWanted records the choice of the user. Turning a plugin on needs an approval.
func (s *Service) setWanted(pluginID string, enabled bool) (*pluginsinfra.ProcessHost, error) {
	if _, err := s.find(pluginID); err != nil {
		return nil, err
	}
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		if enabled && !mp.decision.MayRun() {
			return fmt.Errorf("%w: %s", ErrPluginUntrusted, pluginID)
		}
		mp.enabled = enabled
		mp.stopped = false
		if !enabled {
			s.stopAgentsLocked(pluginID)
			if queue := s.queues[pluginID]; queue != nil {
				queue.forget()
			}
		}
		record := s.records[pluginID]
		record.Enabled = &enabled
		s.records[pluginID] = record
		s.endPanelsLocked()
		host = mp.host
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.saveState()
	s.followEditor()
	return host, err
}

// SetEnabled enables or disables a plugin, persisting the choice across restarts.
// A plugin that waits for an approval cannot be enabled.
func (s *Service) SetEnabled(ctx context.Context, pluginID string, enabled bool) (domain.RuntimeSnapshot, error) {
	host, err := s.setWanted(pluginID, enabled)
	if !enabled && host != nil {
		_ = host.Stop(ctx)
	}
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	if enabled {
		if err := s.launch(ctx, pluginID, (*pluginsinfra.ProcessHost).Start); err != nil {
			s.emit("plugin.updated", pluginID, "crashed")
			if errors.Is(err, ErrPluginUntrusted) {
				return domain.RuntimeSnapshot{}, err
			}
			return s.Get(pluginID)
		}
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.updated", pluginID, string(snap.State))
	}
	return snap, err
}

// Start starts an approved plugin's isolated runtime host.
func (s *Service) Start(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	return s.runHost(ctx, pluginID, "plugin.updated", (*pluginsinfra.ProcessHost).Start)
}

// Restart restarts an isolated plugin host (resets automatic crash-recovery budget).
func (s *Service) Restart(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	return s.runHost(ctx, pluginID, "plugin.recovered", (*pluginsinfra.ProcessHost).Restart)
}

func (s *Service) runHost(ctx context.Context, pluginID, event string, start func(*pluginsinfra.ProcessHost, context.Context) error) (domain.RuntimeSnapshot, error) {
	if _, err := s.setWanted(pluginID, true); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	if err := s.launch(ctx, pluginID, start); err != nil {
		snap, _ := s.Get(pluginID)
		return snap, err
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit(event, pluginID, string(snap.State))
	}
	return snap, err
}

func (s *Service) hostOf(pluginID string) (*pluginsinfra.ProcessHost, error) {
	if _, err := s.find(pluginID); err != nil {
		return nil, err
	}
	var host *pluginsinfra.ProcessHost
	err := lockscope.WithMutexLock(&s.mu, func() error {
		mp, ok := s.plugins[pluginID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrPluginNotFound, pluginID)
		}
		host = mp.host
		return nil
	})
	return host, err
}

// Stop stops a plugin's isolated runtime host cleanly. It stays stopped until
// the user starts it: no event or call wakes it.
func (s *Service) Stop(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	host, err := s.hostOf(pluginID)
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if mp := s.plugins[pluginID]; mp != nil {
			mp.stopped, host = true, mp.host
		}
		return nil
	})
	if err := host.Stop(ctx); err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	snap, err := s.Get(pluginID)
	if err == nil {
		s.emit("plugin.updated", pluginID, string(snap.State))
	}
	return snap, err
}

// HealthCheck probes an active plugin and returns the refreshed runtime snapshot.
func (s *Service) HealthCheck(ctx context.Context, pluginID string) (domain.RuntimeSnapshot, error) {
	host, err := s.hostOf(pluginID)
	if err != nil {
		return domain.RuntimeSnapshot{}, err
	}
	check := func() error { _, err := host.HealthCheck(ctx); return err }
	if state, _, _, _, _, _, _, _, _ := host.RuntimeStatus(); state == domain.StateSleeping {
		check = func() error {
			return s.withProcess(ctx, pluginID, func(host *pluginsinfra.ProcessHost, _ domain.Manifest) error {
				_, err := host.HealthCheck(ctx)
				return err
			})
		}
	}
	if err := check(); err != nil {
		snap, _ := s.Get(pluginID)
		return snap, err
	}
	return s.Get(pluginID)
}

// Shutdown cleanly stops all isolated plugin child processes during daemon teardown.
func (s *Service) Shutdown(ctx context.Context) error {
	var hosts []*pluginsinfra.ProcessHost
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.closing = true
		for mp := range maps.Values(s.plugins) {
			hosts = append(hosts, mp.host)
		}
		return nil
	})
	s.cancel()

	var errs []error
	for _, host := range hosts {
		if err := host.Stop(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	done := make(chan struct{})
	go func() {
		s.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		errs = append(errs, fmt.Errorf("plugin work still running: %w", ctx.Err()))
	}
	return errors.Join(errs...)
}

// registerCredentialLocked adds the credential of a plugin to the list in
// Settings. A plugin without an approval must not put its own text there.
func (s *Service) registerCredentialLocked(mp *managedPlugin) {
	m := mp.discovered.Manifest
	if s.creds == nil || m.Backend == nil || m.Backend.CredentialProvider == "" || !mp.decision.MayRun() {
		return
	}
	s.creds.RegisterProvider(credDomain.ProviderSpec{ID: m.Backend.CredentialProvider, Label: m.Name, Description: m.Description})
}

func (s *Service) snapshotLocked(mp *managedPlugin) domain.RuntimeSnapshot {
	state, pid, restarts, exitCode, lastErr, healthMS, healthyAt, startedAt, stderrTail := mp.host.RuntimeStatus()
	if !mp.enabled && (state == domain.StateStopped || state == domain.StateReady || state == domain.StateSleeping) {
		state = domain.StateDisabled
	}
	m := mp.discovered.Manifest
	record := s.records[m.ID]
	return domain.RuntimeSnapshot{
		ID:            m.ID,
		Name:          m.Name,
		Version:       m.Version,
		Description:   m.Description,
		Author:        m.Author,
		Source:        mp.discovered.Source,
		ManifestPath:  mp.discovered.ManifestPath,
		Builtin:       m.Builtin,
		Enabled:       mp.enabled,
		Trusted:       mp.decision.MayRun(),
		State:         state,
		Approval:      approvalView(approvalFacts(mp.discovered, record.Origin), mp.decision, record.Approval),
		Access:        rules.DescribeAccess(m),
		PID:           pid,
		RestartCount:  restarts,
		MaxRestarts:   maxRestartsOf(m),
		LastExitCode:  exitCode,
		LastError:     lastErr,
		LastHealthMS:  healthMS,
		LastHealthyAt: healthyAt,
		StartedAt:     startedAt,
		StderrTail:    stderrTail,
		WaitingUpdate: s.waitingLocked(m.ID),
		Development:   s.developmentLocked(m.ID),
		AgentTools:    agentToolsLocked(mp),

		AgentStartsStopped:  record.AgentStartsStopped,
		WritableConnections: writableConnections(m, record.Connections),
		Manifest:            m,
	}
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

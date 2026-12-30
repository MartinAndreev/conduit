package pluginsinfra

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/process"
)

const (
	maxStderrTailLines = 40
	maxStderrLineBytes = 512 << 10
	defaultStopGrace   = 1200 * time.Millisecond
	// An MCP server ends when its stdin closes. It gets this long before a signal.
	stdinCloseGrace = 2 * time.Second
)

// SecretResolver resolves a credential for an isolated plugin child process.
type SecretResolver func(ctx context.Context, provider string) (string, error)

// StartGuard decides, right before the process starts, whether it still may.
type StartGuard func(ctx context.Context) error

// ErrStartNotAllowed reports a process that did not start because its guard
// refused or because it has none.
var ErrStartNotAllowed = errors.New("plugin process may not start")

// CrashCallback is invoked asynchronously when an isolated plugin exits unexpectedly.
type CrashCallback func(pluginID string, exitCode int, lastErr string)

// ProcessHost runs a single plugin backend inside an isolated child OS process
// using `internal/process` and communicates over newline-delimited JSON-RPC 2.0.
// Any crash, malformed output, oversized frame, or hang inside the child
// process is isolated and never affects the daemon.
type ProcessHost struct {
	manifest      plugins.Manifest
	baseDir       string
	launcher      process.Launcher
	resolveSecret SecretResolver
	mayStart      StartGuard
	onCrash       CrashCallback
	onChange      func(pluginID, detail string)
	extraEnv      []string
	now           func() time.Time

	loadConnections ConnectionLoader
	toolMemory      *ToolMemory
	onRequest       RequestHandler

	mu               sync.Mutex
	generation       uint64
	proc             process.Process
	conn             *rpcConn
	stopping         bool
	state            plugins.LifecycleState
	pid              int
	restartCount     int
	autoRestartCount int
	lastExitCode     *int
	lastError        string
	lastHealthMS     int64
	lastHealthy      *time.Time
	startedAt        *time.Time
	stderrTail       []string
	secrets          *redactor
	tools            []plugins.ServerTool
	connections      map[string]*hostConnection
	// working counts the calls and requests that did not end yet.
	working int
	usedAt  time.Time
	// previous had the older files of the plugin and may still have a process.
	previous *ProcessHost
	// leaving is open while the last process of this host is being stopped.
	leaving chan struct{}
}

// HostOptions configures a ProcessHost instance.
type HostOptions struct {
	BaseDir       string
	Launcher      process.Launcher
	ResolveSecret SecretResolver
	// MayStart is required for a plugin with a process: without it nothing starts.
	MayStart StartGuard
	OnCrash  CrashCallback
	// OnChange reports a change that no call to the host waits for.
	OnChange func(pluginID, detail string)
	// LoadConnections is called after every start, once the process runs.
	LoadConnections ConnectionLoader
	// ToolMemory is shared by all hosts that a plugin gets. Nil starts a new one.
	ToolMemory *ToolMemory
	// OnRequest answers what the process asks. Without it every request is refused.
	OnRequest RequestHandler
	ExtraEnv  []string
	Now       func() time.Time
	// Previous is the host that this one replaces. Its process is stopped before
	// this host starts one.
	Previous *ProcessHost
}

// NewProcessHost constructs an isolated process host for manifest.
func NewProcessHost(manifest plugins.Manifest, opts HostOptions) *ProcessHost {
	launcher := opts.Launcher
	if launcher == nil {
		launcher = process.ExecLauncher{}
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	toolMemory := opts.ToolMemory
	if toolMemory == nil {
		toolMemory = NewToolMemory()
	}
	return &ProcessHost{
		manifest:      manifest,
		baseDir:       opts.BaseDir,
		launcher:      launcher,
		resolveSecret: opts.ResolveSecret,
		mayStart:      opts.MayStart,
		onCrash:       opts.OnCrash,
		onChange:      opts.OnChange,
		extraEnv:      append([]string(nil), opts.ExtraEnv...),
		now:           nowFn,
		state:         plugins.StateStopped,
		secrets:       newRedactor(nil),

		loadConnections: opts.LoadConnections,
		toolMemory:      toolMemory,
		onRequest:       opts.OnRequest,
		previous:        opts.Previous,
	}
}

// HasOutOfProcessRuntime reports whether this manifest spawns an isolated OS child process.
func (h *ProcessHost) HasOutOfProcessRuntime() bool {
	return h.manifest.Backend != nil &&
		(h.manifest.Backend.Transport == plugins.TransportStdioJSONRPC ||
			h.manifest.Backend.Transport == plugins.TransportMCPStdio)
}

// Start spawns the plugin child process in isolation with a scoped environment
// and begins draining stdout (JSON-RPC) and stderr (redacted ring buffer).
// Built-in descriptor-only manifests transition honestly to StateReady (not fake StateRunning).
// It is for an action of a person: an MCP server may describe its tools anew.
func (h *ProcessHost) Start(ctx context.Context) error {
	return h.start(ctx, false)
}

// Resume is Start without a person, after a scan, an update or a crash. The
// tools of an MCP server do not get looser by it.
func (h *ProcessHost) Resume(ctx context.Context) error {
	return h.start(ctx, true)
}

func (h *ProcessHost) start(ctx context.Context, keepToolMemory bool) error {
	if !h.HasOutOfProcessRuntime() {
		now := h.now()
		return lockscope.WithMutexLock(&h.mu, func() error {
			h.state = plugins.StateReady
			h.startedAt = &now
			h.lastError = ""
			return nil
		})
	}

	var alreadyActive bool
	var myGen uint64
	err := lockscope.WithMutexLock(&h.mu, func() error {
		if h.state == plugins.StateRunning && h.proc != nil {
			alreadyActive = true
			return nil
		}
		if h.state == plugins.StateStarting {
			return fmt.Errorf("plugin %s is already starting", h.manifest.ID)
		}
		h.generation++
		myGen = h.generation
		h.state = plugins.StateStarting
		h.stopping = false
		h.lastError = ""
		if !keepToolMemory {
			h.toolMemory.Forget()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if alreadyActive {
		return nil
	}

	cmdPath := h.manifest.Backend.Command
	if command := rules.ClassifyCommand(cmdPath); command.Kind == rules.CommandInPlugin {
		cmdPath = filepath.Join(h.baseDir, filepath.FromSlash(command.File))
	}

	env, injectedSecrets := h.buildScopedEnv(ctx)
	// Reading the secret can wait for the user, so the check comes after it.
	if err := h.checkMayStart(ctx, myGen); err != nil {
		return err
	}
	proc, startErr := h.launcher.Start(process.Spec{
		Path:       cmdPath,
		Args:       append([]string(nil), h.manifest.Backend.Args...),
		Dir:        h.baseDir,
		Env:        env,
		ReplaceEnv: true,
	})
	if startErr != nil {
		cleanErr := credrules.SanitizeError(startErr, injectedSecrets...)
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			if h.generation == myGen {
				h.state = plugins.StateCrashed
				h.lastError = cleanErr.Error()
			}
			return nil
		})
		return fmt.Errorf("start plugin %s: %w", h.manifest.ID, cleanErr)
	}

	now := h.now()
	secrets := newRedactor(injectedSecrets)
	conn := newRPCConn(proc.Stdin())
	conn.notice = func(line string) { h.appendStderr(secrets, line) }
	state := plugins.StateRunning
	toolsChanged := make(chan struct{}, 1)
	if !h.isMCP() {
		h.answerRequests(conn, secrets)
	} else {
		state = plugins.StateStarting
		newMCPConn(conn, func() {
			select {
			case toolsChanged <- struct{}{}:
			default:
			}
		})
	}
	var cancelledWhileStarting bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.stopping || h.generation != myGen {
			cancelledWhileStarting = true
			return nil
		}
		h.proc = proc
		h.conn = conn
		h.pid = proc.PID()
		h.state = state
		h.startedAt = &now
		h.usedAt = time.Now()
		h.secrets = secrets
		h.connections = map[string]*hostConnection{}
		return nil
	})
	if cancelledWhileStarting {
		_ = proc.KillTree()
		_ = process.Finalize(ctx, proc)
		return errors.New("plugin stopped during startup")
	}

	go conn.write()
	go h.readStdout(conn, proc)
	go h.readStderr(proc, secrets)
	go h.watchExit(proc, myGen)
	if h.isMCP() {
		go h.serveMCP(conn, toolsChanged)
	} else {
		go h.openConnections(conn)
	}
	return nil
}

func (h *ProcessHost) checkMayStart(ctx context.Context, gen uint64) error {
	err := h.awaitOlder(ctx)
	switch {
	case err != nil:
	case h.mayStart == nil:
		err = ErrStartNotAllowed
	default:
		err = h.mayStart(ctx)
	}
	return lockscope.WithMutexLock(&h.mu, func() error {
		if h.stopping || h.generation != gen {
			return errors.Join(errors.New("plugin stopped during startup"), err)
		}
		if err != nil {
			h.state = plugins.StateStopped
			h.lastError = err.Error()
			return fmt.Errorf("start plugin %s: %w", h.manifest.ID, err)
		}
		return nil
	})
}

// Stop terminates the isolated plugin process tree cleanly (including any
// orphan descendants holding pipes open) and finalizes it.
func (h *ProcessHost) Stop(ctx context.Context) error {
	var stopped stoppedProcess
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		stopped = h.detachLocked()
		h.stopping = true
		h.state = plugins.StateStopped
		return nil
	})
	err := h.terminate(ctx, stopped, fmt.Errorf("%w: it was stopped", plugins.ErrPluginNotRunning))
	return errors.Join(err, h.awaitOlder(ctx))
}

// awaitOlder returns when no older process of the plugin runs. Two at once
// would write the same files and use the same connections.
func (h *ProcessHost) awaitOlder(ctx context.Context) error {
	var previous *ProcessHost
	var leaving chan struct{}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		previous, leaving = h.previous, h.leaving
		return nil
	})
	if previous != nil {
		_ = previous.Stop(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			h.previous = nil
			return nil
		})
	}
	if leaving == nil {
		return nil
	}
	select {
	case <-leaving:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type stoppedProcess struct {
	proc process.Process
	conn *rpcConn
	left chan struct{}
}

// detachLocked takes the process away from the host, so that nothing that the
// process still does counts any more. terminate has to follow.
func (h *ProcessHost) detachLocked() stoppedProcess {
	stopped := stoppedProcess{proc: h.proc, conn: h.conn}
	if h.proc != nil {
		stopped.left = make(chan struct{})
		h.leaving = stopped.left
	}
	h.generation++
	h.proc = nil
	h.conn = nil
	h.pid = 0
	h.tools = nil
	h.connections = nil
	return stopped
}

func (h *ProcessHost) terminate(ctx context.Context, stopped stoppedProcess, reason error) error {
	if stopped.conn != nil {
		stopped.conn.fail(reason)
		_ = stopped.conn.stdin.Close()
	}
	proc := stopped.proc
	if proc == nil {
		return nil
	}
	defer close(stopped.left)
	exited, _ := process.ObserveRootExit(proc)
	waitExit := func(limit time.Duration) {
		grace := time.NewTimer(limit)
		defer grace.Stop()
		select {
		case <-exited:
		case <-grace.C:
		case <-ctx.Done():
		}
	}
	if h.isMCP() {
		waitExit(stdinCloseGrace)
	}
	select {
	case <-exited:
	default:
		_ = proc.Interrupt()
		waitExit(defaultStopGrace)
	}
	// Descendants may still hold the pipes or run in the process group.
	_ = proc.KillTree()
	return process.Finalize(ctx, proc)
}

func (h *ProcessHost) changed(detail string) {
	if h.onChange != nil {
		h.onChange(h.manifest.ID, detail)
	}
}

// Restart stops any running process, increments restart count, resets the
// automatic crash-recovery budget (manual recovery), and starts a fresh process.
func (h *ProcessHost) Restart(ctx context.Context) error {
	return h.restartInternal(ctx, false)
}

// AutoRestart restarts the plugin after an unexpected crash, consuming one slot
// of the automatic crash-recovery budget.
func (h *ProcessHost) AutoRestart(ctx context.Context) error {
	return h.restartInternal(ctx, true)
}

func (h *ProcessHost) restartInternal(ctx context.Context, automatic bool) error {
	_ = h.Stop(ctx)
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.restartCount++
		if automatic {
			h.autoRestartCount++
		} else {
			h.autoRestartCount = 0
		}
		return nil
	})
	return h.start(ctx, automatic)
}

// AutoRestartCount returns how many automatic crash restarts occurred since the
// last manual restart.
func (h *ProcessHost) AutoRestartCount() int {
	var n int
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		n = h.autoRestartCount
		return nil
	})
	return n
}

// RuntimeStatus returns the safe redacted runtime status of this host.
func (h *ProcessHost) RuntimeStatus() (plugins.LifecycleState, int, int, *int, string, int64, *time.Time, *time.Time, []string) {
	var (
		state       plugins.LifecycleState
		pid         int
		restarts    int
		exitCopy    *int
		lastErr     string
		healthMS    int64
		healthyCopy *time.Time
		startedCopy *time.Time
		tail        []string
	)
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		state = h.state
		pid = h.pid
		restarts = h.restartCount
		if h.lastExitCode != nil {
			v := *h.lastExitCode
			exitCopy = &v
		}
		lastErr = h.lastError
		healthMS = h.lastHealthMS
		if h.lastHealthy != nil {
			t := *h.lastHealthy
			healthyCopy = &t
		}
		if h.startedAt != nil {
			t := *h.startedAt
			startedCopy = &t
		}
		tail = append([]string(nil), h.stderrTail...)
		return nil
	})
	return state, pid, restarts, exitCopy, lastErr, healthMS, healthyCopy, startedCopy, tail
}

func (h *ProcessHost) buildScopedEnv(ctx context.Context) ([]string, []string) {
	safeKeys := []string{"PATH", "HOME", "USER", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL", "SYSTEMROOT"}
	env := make([]string, 0, len(safeKeys)+len(h.extraEnv)+4)
	for _, k := range safeKeys {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if h.manifest.Backend != nil {
		for _, k := range h.manifest.Backend.EnvPassthrough {
			if v, ok := os.LookupEnv(k); ok {
				env = append(env, k+"="+v)
			}
		}
	}
	env = append(env, "CONDUIT_PLUGIN_ID="+h.manifest.ID)
	// Python would write __pycache__ in the plugin folder and so change its hash.
	env = append(env, "PYTHONDONTWRITEBYTECODE=1")
	env = append(env, h.extraEnv...)

	var secrets []string
	if h.manifest.Backend != nil && h.manifest.Backend.CredentialProvider != "" && h.resolveSecret != nil {
		if secret, err := h.resolveSecret(ctx, h.manifest.Backend.CredentialProvider); err == nil && secret != "" {
			env = append(env, h.manifest.Backend.CredentialVariable()+"="+secret)
			secrets = append(secrets, secret)
		}
	}
	return env, secrets
}

func (h *ProcessHost) readStdout(conn *rpcConn, proc process.Process) {
	err := conn.read(proc.Stdout())
	if err == nil || errors.Is(err, os.ErrClosed) {
		return
	}
	// The output can no longer be split into messages, so the process is useless.
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.conn == conn {
			h.state = plugins.StateDegraded
			h.lastError = h.secrets.text("stdout protocol error: " + err.Error())
		}
		return nil
	})
	conn.fail(fmt.Errorf("%w: stdout protocol error: %w", plugins.ErrPluginCrashed, err))
	_ = proc.KillTree()
}

func (h *ProcessHost) readStderr(proc process.Process, secrets *redactor) {
	_ = readLines(proc.Stderr(), maxStderrLineBytes, func(line []byte, tooLong *envelopeScanner) {
		if tooLong != nil {
			line = []byte("[a very long line was left out]")
		}
		h.appendStderr(secrets, string(line))
	})
}

func (h *ProcessHost) appendStderr(secrets *redactor, line string) {
	clean := truncate(secrets.text(strings.TrimSpace(line)), maxErrorChars)
	if clean == "" {
		return
	}
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.stderrTail = append(h.stderrTail, clean)
		if len(h.stderrTail) > maxStderrTailLines {
			h.stderrTail = h.stderrTail[len(h.stderrTail)-maxStderrTailLines:]
		}
		return nil
	})
}

func (h *ProcessHost) watchExit(proc process.Process, gen uint64) {
	// Observe root exit independently of stdout/stderr pipe EOF so orphan
	// descendants holding pipes open cannot hide a root crash.
	rootExited, rootResult := process.ObserveRootExit(proc)
	<-rootExited
	res := rootResult()
	_ = proc.KillTree()
	_ = process.FinalizeWithin(proc, 500*time.Millisecond)

	var (
		conn      *rpcConn
		isCurrent bool
		wasStop   bool
		onCrash   CrashCallback
		pluginID  string
		exitCode  int
		finalErr  string
	)
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.proc != proc || h.generation != gen {
			return nil
		}
		isCurrent = true
		wasStop = h.stopping
		conn = h.conn
		h.proc = nil
		h.conn = nil
		h.pid = 0
		h.tools = nil
		h.connections = nil
		exitCode = res.ExitCode
		h.lastExitCode = &exitCode

		if !wasStop {
			h.state = plugins.StateCrashed
			var crashMsg string
			if len(h.stderrTail) > 0 {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d): %s", exitCode, h.stderrTail[len(h.stderrTail)-1])
			} else if res.Err != nil {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d): %s", exitCode, res.Err)
			} else {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d)", exitCode)
			}
			h.lastError = h.secrets.text(crashMsg)
		} else {
			h.state = plugins.StateStopped
		}
		onCrash = h.onCrash
		pluginID = h.manifest.ID
		finalErr = h.lastError
		return nil
	})

	if isCurrent && conn != nil {
		conn.fail(fmt.Errorf("%w: %s", plugins.ErrPluginCrashed, finalErr))
	}
	if isCurrent && !wasStop {
		if onCrash != nil {
			go onCrash(pluginID, exitCode, finalErr)
		}
	}
}

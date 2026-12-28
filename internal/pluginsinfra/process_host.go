package pluginsinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
	"github.com/MartinAndreev/conduit/internal/process"
)

const (
	maxStderrTailLines = 40
	defaultCallTimeout = 8 * time.Second
	defaultStopGrace   = 1200 * time.Millisecond
	maxRPCScannerBytes = 4 * 1024 * 1024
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

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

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
	extraEnv      []string
	now           func() time.Time

	mu               sync.Mutex
	generation       uint64
	proc             process.Process
	stdin            io.WriteCloser
	writeMu          sync.Mutex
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
	secrets          []string

	nextID  atomic.Int64
	pendMu  sync.Mutex
	pending map[int64]chan rpcResponse
}

// HostOptions configures a ProcessHost instance.
type HostOptions struct {
	BaseDir       string
	Launcher      process.Launcher
	ResolveSecret SecretResolver
	// MayStart is required for a plugin with a process: without it nothing starts.
	MayStart StartGuard
	OnCrash  CrashCallback
	ExtraEnv []string
	Now      func() time.Time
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
	return &ProcessHost{
		manifest:      manifest,
		baseDir:       opts.BaseDir,
		launcher:      launcher,
		resolveSecret: opts.ResolveSecret,
		mayStart:      opts.MayStart,
		onCrash:       opts.OnCrash,
		extraEnv:      append([]string(nil), opts.ExtraEnv...),
		now:           nowFn,
		state:         plugins.StateStopped,
		pending:       make(map[int64]chan rpcResponse),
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
func (h *ProcessHost) Start(ctx context.Context) error {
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
	var cancelledWhileStarting bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.stopping || h.generation != myGen {
			cancelledWhileStarting = true
			return nil
		}
		h.proc = proc
		h.stdin = proc.Stdin()
		h.pid = proc.PID()
		h.state = plugins.StateRunning
		h.startedAt = &now
		h.secrets = injectedSecrets
		return nil
	})
	if cancelledWhileStarting {
		_ = proc.KillTree()
		_ = process.Finalize(ctx, proc)
		return errors.New("plugin stopped during startup")
	}

	go h.readStdout(proc, myGen)
	go h.readStderr(proc)
	go h.watchExit(proc, myGen)
	return nil
}

func (h *ProcessHost) checkMayStart(ctx context.Context, gen uint64) error {
	err := ErrStartNotAllowed
	if h.mayStart != nil {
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
	var proc process.Process
	var stdin io.WriteCloser
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.generation++
		proc = h.proc
		stdin = h.stdin
		h.stopping = true
		h.proc = nil
		h.stdin = nil
		h.pid = 0
		h.state = plugins.StateStopped
		return nil
	})

	h.failAllPending(errors.New("plugin stopped"))

	if stdin != nil {
		_ = stdin.Close()
	}
	if proc == nil {
		return nil
	}

	_ = proc.Interrupt()
	exited, _ := process.ObserveRootExit(proc)
	grace := time.NewTimer(defaultStopGrace)
	defer grace.Stop()
	select {
	case <-exited:
		// Root exited, but descendants may still hold stdio pipes or run in the process group.
		_ = proc.KillTree()
	case <-grace.C:
		_ = proc.KillTree()
	case <-ctx.Done():
		_ = proc.KillTree()
	}
	return process.Finalize(ctx, proc)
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
	return h.Start(ctx)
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

// Call invokes a JSON-RPC 2.0 method on the isolated plugin child process.
func (h *ProcessHost) Call(ctx context.Context, method string, params any, resultOut any) error {
	var proc process.Process
	var stdin io.WriteCloser
	var state plugins.LifecycleState
	var secrets []string
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		proc = h.proc
		stdin = h.stdin
		state = h.state
		secrets = append([]string(nil), h.secrets...)
		return nil
	})

	if proc == nil || stdin == nil || state != plugins.StateRunning {
		return fmt.Errorf("%w: %s (state=%s)", plugins.ErrPluginNotRunning, h.manifest.ID, state)
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCallTimeout)
		defer cancel()
	}

	id := h.nextID.Add(1)
	respCh := make(chan rpcResponse, 1)
	_ = lockscope.WithMutexLock(&h.pendMu, func() error {
		h.pending[id] = respCh
		return nil
	})
	defer func() {
		_ = lockscope.WithMutexLock(&h.pendMu, func() error {
			delete(h.pending, id)
			return nil
		})
	}()

	payload, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return credrules.SanitizeError(err, secrets...)
	}
	payload = append(payload, '\n')

	var writeErr error
	_ = lockscope.WithMutexLock(&h.writeMu, func() error {
		_, writeErr = stdin.Write(payload)
		return nil
	})
	if writeErr != nil {
		return fmt.Errorf("%w: write %s: %w", plugins.ErrPluginCrashed, method, credrules.SanitizeError(writeErr, secrets...))
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case resp, ok := <-respCh:
		if !ok {
			return fmt.Errorf("%w: %s disconnected during %s", plugins.ErrPluginCrashed, h.manifest.ID, method)
		}
		if resp.Error != nil {
			msg := credrules.RedactSecrets(resp.Error.Message, secrets...)
			if resp.Error.Code == -32099 {
				return fmt.Errorf("%w: %s", plugins.ErrPluginCrashed, msg)
			}
			return fmt.Errorf("plugin rpc %s (%d): %s", method, resp.Error.Code, msg)
		}
		if resultOut != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, resultOut); err != nil {
				return fmt.Errorf("decode plugin rpc %s response: %w", method, credrules.SanitizeError(err, secrets...))
			}
		}
		return nil
	}
}

// HealthCheck pings an active out-of-process plugin and records round-trip latency.
// For built-in descriptor-only plugins without a spawned process, it returns ErrPluginNotRunning
// instead of faking a green 0ms health ping.
func (h *ProcessHost) HealthCheck(ctx context.Context) (time.Duration, error) {
	if !h.HasOutOfProcessRuntime() {
		return 0, fmt.Errorf("%w: %s is a declarative built-in descriptor (no out-of-process RPC runtime)", plugins.ErrPluginNotRunning, h.manifest.ID)
	}
	timeout := 3 * time.Second
	if h.manifest.Backend.HealthTimeoutMS > 0 {
		timeout = time.Duration(h.manifest.Backend.HealthTimeoutMS) * time.Millisecond
	}
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	var out map[string]any
	if err := h.Call(hctx, "health.ping", map[string]any{}, &out); err != nil {
		return 0, err
	}
	elapsed := time.Since(start)
	now := h.now()
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		h.lastHealthMS = elapsed.Milliseconds()
		h.lastHealthy = &now
		return nil
	})
	return elapsed, nil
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

func (h *ProcessHost) readStdout(proc process.Process, gen uint64) {
	scanner := bufio.NewScanner(proc.Stdout())
	scanner.Buffer(make([]byte, 0, 64*1024), maxRPCScannerBytes)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var resp rpcResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			h.appendStderr("[protocol] malformed json-rpc output ignored")
			continue
		}
		var ch chan rpcResponse
		var ok bool
		_ = lockscope.WithMutexLock(&h.pendMu, func() error {
			ch, ok = h.pending[resp.ID]
			if ok {
				delete(h.pending, resp.ID)
			}
			return nil
		})
		if ok {
			ch <- resp
			close(ch)
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		// e.g., RPC response exceeded maxRPCScannerBytes (4MB): degrade/fail cleanly
		// and terminate the stuck child so it never masquerades as healthy.
		var secrets []string
		_ = lockscope.WithMutexLock(&h.mu, func() error {
			if h.proc == proc && h.generation == gen && !h.stopping {
				secrets = append([]string(nil), h.secrets...)
				h.state = plugins.StateDegraded
				h.lastError = credrules.RedactSecrets("stdout protocol error: "+scanErr.Error(), secrets...)
			}
			return nil
		})
		h.failAllPending(fmt.Errorf("%w: stdout protocol error: %w", plugins.ErrPluginCrashed, credrules.SanitizeError(scanErr, secrets...)))
		_ = proc.KillTree()
	}
}

func (h *ProcessHost) readStderr(proc process.Process) {
	scanner := bufio.NewScanner(proc.Stderr())
	scanner.Buffer(make([]byte, 0, 16*1024), 512*1024)
	for scanner.Scan() {
		h.appendStderr(scanner.Text())
	}
}

func (h *ProcessHost) appendStderr(line string) {
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		clean := credrules.RedactSecrets(strings.TrimSpace(line), h.secrets...)
		if clean == "" {
			return nil
		}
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
		secrets := append([]string(nil), h.secrets...)
		h.proc = nil
		h.stdin = nil
		h.pid = 0
		exitCode = res.ExitCode
		h.lastExitCode = &exitCode

		if !wasStop {
			h.state = plugins.StateCrashed
			var crashMsg string
			if len(h.stderrTail) > 0 {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d): %s", exitCode, h.stderrTail[len(h.stderrTail)-1])
			} else if res.Err != nil {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d): %s", exitCode, credrules.RedactSecrets(res.Err.Error(), secrets...))
			} else {
				crashMsg = fmt.Sprintf("plugin exited unexpectedly (code=%d)", exitCode)
			}
			h.lastError = credrules.RedactSecrets(crashMsg, secrets...)
		} else {
			h.state = plugins.StateStopped
		}
		onCrash = h.onCrash
		pluginID = h.manifest.ID
		finalErr = h.lastError
		return nil
	})

	if isCurrent && !wasStop {
		h.failAllPending(fmt.Errorf("%w: %s", plugins.ErrPluginCrashed, finalErr))
		if onCrash != nil {
			go onCrash(pluginID, exitCode, finalErr)
		}
	}
}

func (h *ProcessHost) failAllPending(err error) {
	var pending map[int64]chan rpcResponse
	_ = lockscope.WithMutexLock(&h.pendMu, func() error {
		pending = h.pending
		h.pending = make(map[int64]chan rpcResponse)
		return nil
	})
	for id, ch := range pending {
		ch <- rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &rpcError{Code: -32099, Message: err.Error()},
		}
		close(ch)
	}
}

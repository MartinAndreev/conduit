package pluginsinfra

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const defaultCallTimeout = 8 * time.Second

// Call invokes a method of the plugin process and decodes its answer. Errors
// are of type *plugins.CallError.
func (h *ProcessHost) Call(ctx context.Context, method string, params any, resultOut any) error {
	timeout := h.declaredTimeout(method)
	if _, bounded := ctx.Deadline(); timeout == 0 && !bounded {
		timeout = defaultCallTimeout
	}
	raw, err := h.request(ctx, timeout, method, params)
	if err != nil || resultOut == nil || len(raw) == 0 {
		return err
	}
	if err := json.Unmarshal(raw, resultOut); err != nil {
		return &plugins.CallError{Code: plugins.CallInvalidAnswer, Message: "the answer to " + method + " has an unexpected form", Cause: err}
	}
	return nil
}

// CallDeclared invokes a method that the manifest declares and returns its
// answer as it is. For an MCP server the method is one of its tools. It never
// takes longer than the timeout of the method.
func (h *ProcessHost) CallDeclared(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	timeout := h.declaredTimeout(method)
	if timeout == 0 {
		timeout = defaultCallTimeout
	}
	if h.isMCP() {
		return h.callServerTool(ctx, timeout, method, params)
	}
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	return h.request(ctx, timeout, method, params)
}

func (h *ProcessHost) declaredTimeout(method string) time.Duration {
	if h.manifest.Backend == nil {
		return 0
	}
	for _, declared := range h.manifest.Backend.Methods {
		if declared.Name == method {
			return time.Duration(declared.TimeoutMS) * time.Millisecond
		}
	}
	return 0
}

// request waits until the process is ready, makes the call and hides the
// secrets in its answer. The timeout covers all of it; 0 leaves it to ctx.
func (h *ProcessHost) request(ctx context.Context, timeout time.Duration, method string, params any) (json.RawMessage, error) {
	var conn *rpcConn
	var secrets *redactor
	var state plugins.LifecycleState
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		secrets, state = h.secrets, h.state
		if h.conn != nil && (state == plugins.StateRunning || state == plugins.StateStarting) {
			conn = h.conn
			h.working++
		}
		return nil
	})
	if conn == nil {
		return nil, h.notRunning(state)
	}
	defer h.worked()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	select {
	case <-conn.ready:
	case <-conn.done:
		return nil, secrets.err(conn.brokenBefore(method))
	case <-ctx.Done():
		return nil, givenUp(ctx, method)
	}
	return callRedacted(ctx, conn, secrets, method, params)
}

func callRedacted(ctx context.Context, conn *rpcConn, secrets *redactor, method string, params any) (json.RawMessage, error) {
	raw, err := conn.call(ctx, method, params)
	if err != nil {
		return nil, secrets.err(err)
	}
	raw, err = secrets.json(raw)
	if err != nil {
		return nil, &plugins.CallError{Code: plugins.CallInvalidAnswer, Message: "the answer to " + method + " is not valid JSON", Cause: err}
	}
	return raw, nil
}

func (h *ProcessHost) notRunning(state plugins.LifecycleState) error {
	return &plugins.CallError{
		Code:    plugins.CallUnavailable,
		Message: fmt.Sprintf("plugin %s is not running (%s)", h.manifest.ID, state),
		Cause:   plugins.ErrCallNotSent,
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
	method := "health.ping"
	if h.isMCP() {
		method = "ping"
	}
	start := time.Now()
	if _, err := h.request(ctx, timeout, method, struct{}{}); err != nil {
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

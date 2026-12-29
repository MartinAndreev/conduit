package approvals

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

// ExecutorFunc adapts a plain function to ActionExecutor.
type ExecutorFunc func(ctx context.Context, card ApprovalCard) (ActionExecutionResult, error)

func (f ExecutorFunc) ExecuteApprovedAction(ctx context.Context, card ApprovalCard) (ActionExecutionResult, error) {
	return f(ctx, card)
}

// ExecutorRegistry maps approved external MCP tool names to concrete connector
// executors (wired by CON-8/16/17/19 or tests). Unregistered tools deterministically
// fail with ErrConnectorUnavailable rather than faking external success.
type ExecutorRegistry struct {
	mu       sync.Mutex
	handlers map[domainmcp.ToolName]ActionExecutor
	families []executorFamily
}

// executorFamily runs tools whose names are known only at run time.
type executorFamily struct {
	names func() []domainmcp.ToolName
	exec  ActionExecutor
}

// NewExecutorRegistry constructs an empty thread-safe ExecutorRegistry.
func NewExecutorRegistry() *ExecutorRegistry {
	return &ExecutorRegistry{
		handlers: make(map[domainmcp.ToolName]ActionExecutor),
	}
}

// Register binds toolName to exec. Refuses ToolPRMerge unconditionally.
func (r *ExecutorRegistry) Register(toolName domainmcp.ToolName, exec ActionExecutor) {
	if toolName == "" || toolName == domainmcp.ToolPRMerge || exec == nil {
		return
	}
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		if r.handlers == nil {
			r.handlers = make(map[domainmcp.ToolName]ActionExecutor)
		}
		r.handlers[toolName] = exec
		return nil
	})
}

// RegisterFamily binds all tools that names returns at the time of the call.
// A tool that is registered by its own name comes first.
func (r *ExecutorRegistry) RegisterFamily(names func() []domainmcp.ToolName, exec ActionExecutor) {
	if names == nil || exec == nil {
		return
	}
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		r.families = append(r.families, executorFamily{names: names, exec: exec})
		return nil
	})
}

func (r *ExecutorRegistry) find(toolName domainmcp.ToolName) ActionExecutor {
	var exec ActionExecutor
	var families []executorFamily
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		exec, families = r.handlers[toolName], r.families
		return nil
	})
	for _, family := range families {
		if exec == nil && slices.Contains(family.names(), toolName) {
			exec = family.exec
		}
	}
	return exec
}

// HasConnector reports whether toolName has a registered action executor.
func (r *ExecutorRegistry) HasConnector(toolName domainmcp.ToolName) bool {
	if r == nil || toolName == "" || toolName == domainmcp.ToolPRMerge {
		return false
	}
	return r.find(toolName) != nil
}

// RegisteredTools returns the sorted list of tool names currently wired with
// concrete action executors.
func (r *ExecutorRegistry) RegisteredTools() []domainmcp.ToolName {
	if r == nil {
		return nil
	}
	var out []domainmcp.ToolName
	var families []executorFamily
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		out = make([]domainmcp.ToolName, 0, len(r.handlers))
		for k := range r.handlers {
			out = append(out, k)
		}
		families = r.families
		return nil
	})
	for _, family := range families {
		out = append(out, family.names()...)
	}
	slices.Sort(out)
	return out
}

// ExecuteApprovedAction looks up the registered connector for card.ToolName and
// executes it outside the registry mutex.
func (r *ExecutorRegistry) ExecuteApprovedAction(ctx context.Context, card ApprovalCard) (ActionExecutionResult, error) {
	if card.ToolName == domainmcp.ToolPRMerge {
		return ActionExecutionResult{}, ErrForbiddenTool
	}
	exec := r.find(card.ToolName)
	if exec == nil {
		return ActionExecutionResult{}, fmt.Errorf("%w: no connector configured for %s", ErrConnectorUnavailable, card.ToolName)
	}
	return exec.ExecuteApprovedAction(ctx, card)
}

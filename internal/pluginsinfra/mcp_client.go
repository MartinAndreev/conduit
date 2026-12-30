package pluginsinfra

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const (
	methodInitialize       = "initialize"
	methodListTools        = "tools/list"
	methodCallTool         = "tools/call"
	noteInitialized        = "notifications/initialized"
	noteCancelled          = "notifications/cancelled"
	noteToolsChanged       = "notifications/tools/list_changed"
	mcpToolTimeout         = 60 * time.Second
	listToolsTimeout       = 30 * time.Second
	maxToolPages           = 50
	maxServerTools         = 512
	maxReportedToolProblem = 5
)

// A server may need to download itself first, as npx and uvx do. Tests shorten it.
var mcpStartTimeout = 2 * time.Minute

// mcpVersions are the versions with the initialize handshake, the offered one
// first. A server may answer with another one that it prefers. What the newer
// ones add is optional over stdio, and Conduit does not declare it.
var mcpVersions = []string{"2025-03-26", "2025-11-25", "2025-06-18", "2024-11-05"}

func (h *ProcessHost) isMCP() bool {
	return h.manifest.Backend != nil && h.manifest.Backend.Transport == plugins.TransportMCPStdio
}

func newMCPConn(conn *rpcConn, toolsChanged func()) {
	conn.cancelNote = func(id int64, reason string) rpcNotification {
		return rpcNotification{JSONRPC: "2.0", Method: noteCancelled, Params: map[string]any{"requestId": id, "reason": reason}}
	}
	conn.onNotify = func(method string) {
		if method == noteToolsChanged {
			toolsChanged()
		}
	}
	conn.onRequest = func(method string, _ json.RawMessage) (any, *rpcError) {
		if method == "ping" {
			return struct{}{}, nil
		}
		return nil, &rpcError{Code: rpcMethodNotFound, Message: "Conduit does not support " + truncate(method, 100)}
	}
}

// serveMCP does the handshake and then keeps the list of tools up to date until
// the process ends.
func (h *ProcessHost) serveMCP(conn *rpcConn, toolsChanged <-chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), mcpStartTimeout)
	tools, err := h.initializeMCP(ctx, conn)
	cancel()
	if err != nil {
		h.abandon(conn, fmt.Errorf("the MCP server did not start: %w", err))
		return
	}
	if !h.setServerTools(conn, tools) {
		return
	}
	conn.markReady()
	h.changed("started")

	for {
		select {
		case <-conn.done:
			return
		case <-toolsChanged:
		}
		ctx, cancel := context.WithTimeout(context.Background(), listToolsTimeout)
		tools, err := h.listServerTools(ctx, conn)
		cancel()
		if err != nil {
			conn.notice("[mcp] the changed list of tools could not be read: " + err.Error())
			continue
		}
		if h.setServerTools(conn, tools) {
			h.changed("tools")
		}
	}
}

func (h *ProcessHost) setServerTools(conn *rpcConn, tools []plugins.ServerTool) bool {
	var current bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if current = h.conn == conn; current {
			h.toolMemory.settle(tools, h.manifest.Backend.Methods)
			h.tools = tools
			h.state = plugins.StateRunning
		}
		return nil
	})
	return current
}

// ServerTools returns the tools that a running MCP server lists.
func (h *ProcessHost) ServerTools() []plugins.ServerTool {
	var tools []plugins.ServerTool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if h.state == plugins.StateRunning {
			tools = slices.Clone(h.tools)
		}
		return nil
	})
	return tools
}

func (h *ProcessHost) initializeMCP(ctx context.Context, conn *rpcConn) ([]plugins.ServerTool, error) {
	raw, err := conn.call(ctx, methodInitialize, map[string]any{
		"protocolVersion": mcpVersions[0],
		"capabilities":    struct{}{},
		"clientInfo":      map[string]string{"name": "conduit", "version": buildinfo.Version()},
	})
	if err != nil {
		return nil, err
	}
	var hello struct {
		ProtocolVersion string `json:"protocolVersion"`
		Capabilities    struct {
			Tools *struct{} `json:"tools"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &hello); err != nil {
		return nil, fmt.Errorf("its answer to initialize is not valid: %w", err)
	}
	if !slices.Contains(mcpVersions, hello.ProtocolVersion) {
		return nil, fmt.Errorf("it speaks MCP version %q, and Conduit speaks %s", truncate(hello.ProtocolVersion, 40), strings.Join(mcpVersions, ", "))
	}
	if err := conn.post(rpcNotification{JSONRPC: "2.0", Method: noteInitialized}); err != nil {
		return nil, err
	}
	if hello.Capabilities.Tools == nil {
		return nil, nil
	}
	return h.listServerTools(ctx, conn)
}

type mcpTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint    *bool `json:"readOnlyHint"`
		DestructiveHint *bool `json:"destructiveHint"`
		OpenWorldHint   *bool `json:"openWorldHint"`
	} `json:"annotations"`
}

func (h *ProcessHost) listServerTools(ctx context.Context, conn *rpcConn) ([]plugins.ServerTool, error) {
	var (
		tools    []plugins.ServerTool
		problems []string
		cursor   string
	)
	names, cursors := map[string]bool{}, map[string]bool{}
	for range maxToolPages {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := conn.call(ctx, methodListTools, params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("its list of tools is not valid: %w", err)
		}
		for _, rawTool := range page.Tools {
			if len(tools) == maxServerTools {
				conn.notice(fmt.Sprintf("[mcp] only the first %d tools are used", maxServerTools))
				return tools, nil
			}
			var listed mcpTool
			if err := json.Unmarshal(rawTool, &listed); err != nil {
				problems = append(problems, "a tool without a valid description is left out")
				continue
			}
			tool := plugins.ServerTool{
				Name: listed.Name, Description: listed.Description, InputSchema: listed.InputSchema,
				ReadOnlyHint: listed.Annotations.ReadOnlyHint, DestructiveHint: listed.Annotations.DestructiveHint,
				OpenWorldHint: listed.Annotations.OpenWorldHint,
			}
			problem := rules.ServerToolProblem(tool)
			if names[tool.Name] {
				problem = "its name is used twice"
			}
			if problem != "" {
				problems = append(problems, fmt.Sprintf("tool %q is left out: %s", truncate(tool.Name, 100), problem))
				continue
			}
			names[tool.Name] = true
			tools = append(tools, tool)
		}
		cursor = page.NextCursor
		if cursor == "" || cursors[cursor] {
			break
		}
		cursors[cursor] = true
	}
	for _, problem := range problems[:min(len(problems), maxReportedToolProblem)] {
		conn.notice("[mcp] " + problem)
	}
	return tools, nil
}

type mcpToolResult struct {
	IsError           bool            `json:"isError"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	Content           []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Data     string `json:"data"`
		MimeType string `json:"mimeType"`
		URI      string `json:"uri"`
		Name     string `json:"name"`
		Resource struct {
			URI  string `json:"uri"`
			Text string `json:"text"`
		} `json:"resource"`
	} `json:"content"`
}

// callServerTool returns the result of tools/call as the server sent it. A
// result with isError is an error.
func (h *ProcessHost) callServerTool(ctx context.Context, timeout time.Duration, tool string, args json.RawMessage) (json.RawMessage, error) {
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	raw, err := h.request(ctx, timeout, methodCallTool, map[string]any{"name": tool, "arguments": args})
	if err != nil {
		return nil, err
	}
	result, err := decodeToolResult(tool, raw)
	if err != nil {
		return nil, err
	}
	if result.IsError {
		text, _ := result.blocks()
		message := strings.TrimSpace(strings.Join(text, "\n"))
		if message == "" {
			message = tool + " failed without a message"
		}
		return nil, &plugins.CallError{Code: plugins.CallFailed, Message: truncate(message, maxErrorChars)}
	}
	return raw, nil
}

func decodeToolResult(tool string, raw json.RawMessage) (mcpToolResult, error) {
	var result mcpToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return result, &plugins.CallError{Code: plugins.CallInvalidAnswer, Message: "the answer of " + tool + " is not a tool result", Cause: err}
	}
	return result, nil
}

// blocks turns the content into text and images. Content that agents cannot
// use is named instead of dropped.
func (r mcpToolResult) blocks() ([]string, []plugins.ToolImage) {
	var text []string
	var images []plugins.ToolImage
	for _, block := range r.Content {
		switch block.Type {
		case "text":
			text = append(text, block.Text)
		case "image":
			_, err := base64.StdEncoding.DecodeString(block.Data)
			if err != nil || !strings.HasPrefix(block.MimeType, "image/") {
				text = append(text, "[an image that is not valid was left out]")
				continue
			}
			images = append(images, plugins.ToolImage{Data: block.Data, MimeType: block.MimeType})
		case "resource_link":
			text = append(text, fmt.Sprintf("[link] %s %s", block.Name, block.URI))
		case "resource":
			if block.Resource.Text != "" {
				text = append(text, block.Resource.URI+"\n"+block.Resource.Text)
				continue
			}
			text = append(text, "[a binary resource was left out] "+block.Resource.URI)
		default:
			text = append(text, fmt.Sprintf("[content of type %q was left out]", truncate(block.Type, 40)))
		}
	}
	return text, images
}

// CallTool runs a tool for an agent. target is the method of a tool from the
// manifest, or the name of a tool of an MCP server.
func (h *ProcessHost) CallTool(ctx context.Context, target string, args json.RawMessage) (plugins.AgentToolAnswer, error) {
	if !h.isMCP() {
		result, err := h.CallDeclared(ctx, target, args)
		return plugins.AgentToolAnswer{Result: result}, err
	}
	timeout := h.declaredTimeout(target)
	if timeout == 0 {
		timeout = mcpToolTimeout
	}
	raw, err := h.callServerTool(ctx, timeout, target, args)
	if err != nil {
		return plugins.AgentToolAnswer{}, err
	}
	result, err := decodeToolResult(target, raw)
	if err != nil {
		return plugins.AgentToolAnswer{}, err
	}
	answer := plugins.AgentToolAnswer{}
	answer.Text, answer.Images = result.blocks()
	if len(answer.Text) == 0 {
		answer.Result = result.StructuredContent
	}
	return answer, nil
}

// abandon stops a process that cannot be used, without the restart that follows
// a crash: it would fail in the same way.
func (h *ProcessHost) abandon(conn *rpcConn, reason error) {
	var stopped stoppedProcess
	var current bool
	_ = lockscope.WithMutexLock(&h.mu, func() error {
		if current = h.conn == conn; !current {
			return nil
		}
		reason = h.secrets.err(reason)
		stopped = h.detachLocked()
		h.state = plugins.StateCrashed
		h.lastError = truncate(reason.Error(), maxErrorChars)
		return nil
	})
	if !current {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = h.terminate(ctx, stopped, errors.Join(plugins.ErrPluginNotRunning, reason))
	h.changed("crashed")
}

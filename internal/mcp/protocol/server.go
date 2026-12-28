// Package protocol implements a bounded, zero-external-dependency NDJSON
// JSON-RPC 2.0 MCP server transport handler supporting initialize,
// notifications/initialized, notifications/cancelled, ping, tools/list, and
// tools/call.
package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	// ProtocolVersionLatest is the newest MCP protocol version advertised by
	// this server. Newer client-offered versions negotiate down to this value.
	ProtocolVersionLatest = "2025-03-26"
	// ProtocolVersionLegacy is also supported when explicitly requested.
	ProtocolVersionLegacy = "2024-11-05"

	// DefaultMaxLineBytes caps one NDJSON request line (1 MiB). Exceeding it
	// immediately closes the connection rather than attempting stream resync.
	DefaultMaxLineBytes = 1 << 20

	// DefaultMaxConcurrentCalls caps concurrent in-flight requests per connection.
	DefaultMaxConcurrentCalls = 8

	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

var (
	// ErrLineTooLong reports an incoming NDJSON frame exceeding MaxLineBytes.
	ErrLineTooLong = errors.New("mcp json-rpc frame exceeds maximum line size")
)

// ServerInfo identifies the MCP server during initialize.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ToolDefinition is one entry returned by tools/list.
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// CallToolParams is the decoded params of tools/call.
type CallToolParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ContentItem is one MCP tool content element (text or base64 image).
type ContentItem struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// CallToolResult is the MCP result payload for tools/call.
type CallToolResult struct {
	Content           []ContentItem `json:"content"`
	StructuredContent any           `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError,omitempty"`
}

// RPCError is a typed JSON-RPC 2.0 error returned directly on the wire.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("json-rpc error %d: %s", e.Code, e.Message)
}

// Handler executes MCP requests for one authenticated session.
type Handler interface {
	ListTools(ctx context.Context) ([]ToolDefinition, error)
	CallTool(ctx context.Context, params CallToolParams) (CallToolResult, error)
}

// Options customizes framing limits and metadata on Server.
type Options struct {
	Info               ServerInfo
	MaxLineBytes       int
	MaxConcurrentCalls int
	// ToolsChanged makes the server tell its client that the tools changed.
	ToolsChanged <-chan struct{}
}

// Server serves MCP JSON-RPC 2.0 over one authenticated bidirectional stream.
type Server struct {
	handler            Handler
	info               ServerInfo
	maxLineBytes       int
	maxConcurrentCalls int
	toolsChanged       <-chan struct{}
}

// NewServer constructs a protocol Server delegating tool listing and calls to handler.
func NewServer(handler Handler, opts Options) *Server {
	info := opts.Info
	if info.Name == "" {
		info.Name = "conduit"
	}
	if info.Version == "" {
		info.Version = "0.1.0"
	}
	maxLine := opts.MaxLineBytes
	if maxLine <= 0 {
		maxLine = DefaultMaxLineBytes
	}
	maxConc := opts.MaxConcurrentCalls
	if maxConc <= 0 {
		maxConc = DefaultMaxConcurrentCalls
	}
	return &Server{
		handler:            handler,
		info:               info,
		maxLineBytes:       maxLine,
		maxConcurrentCalls: maxConc,
		toolsChanged:       opts.ToolsChanged,
	}
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// ServeConn reads NDJSON JSON-RPC frames from rw until EOF, context
// cancellation, or an unrecoverable framing error (such as ErrLineTooLong).
// On exit it cancels all in-flight requests and waits for them to finish.
func (s *Server) ServeConn(ctx context.Context, rw io.ReadWriter) error {
	connCtx, connCancel := context.WithCancel(ctx)
	defer connCancel()

	var writeMu sync.Mutex
	writeMessage := func(message any) error {
		encoded, err := json.Marshal(message)
		if err != nil {
			return err
		}
		encoded = append(encoded, '\n')
		return lockscope.WithMutexLock(&writeMu, func() error {
			_, err := rw.Write(encoded)
			return err
		})
	}

	writeResp := func(resp rpcResponse) error { return writeMessage(resp) }

	var inflightMu sync.Mutex
	inflight := make(map[string]context.CancelFunc)
	registerCancel := func(key string, cancel context.CancelFunc) bool {
		var inserted bool
		_ = lockscope.WithMutexLock(&inflightMu, func() error {
			if _, exists := inflight[key]; exists {
				return nil
			}
			inflight[key] = cancel
			inserted = true
			return nil
		})
		return inserted
	}
	unregisterCancel := func(key string) {
		_ = lockscope.WithMutexLock(&inflightMu, func() error {
			delete(inflight, key)
			return nil
		})
	}
	cancelByID := func(key string) {
		var cancel context.CancelFunc
		_ = lockscope.WithMutexLock(&inflightMu, func() error {
			cancel = inflight[key]
			return nil
		})
		if cancel != nil {
			cancel()
		}
	}

	sem := make(chan struct{}, s.maxConcurrentCalls)
	var wg sync.WaitGroup
	defer func() {
		connCancel()
		wg.Wait()
	}()

	initialized := make(chan struct{})
	var initializedOnce sync.Once
	if s.toolsChanged != nil {
		wg.Go(func() {
			select {
			case <-initialized:
			case <-connCtx.Done():
				return
			}
			for {
				select {
				case <-s.toolsChanged:
					_ = writeMessage(rpcNotification{JSONRPC: "2.0", Method: "notifications/tools/list_changed"})
				case <-connCtx.Done():
					return
				}
			}
		})
	}

	reader := bufio.NewReaderSize(rw, 16*1024)
	for {
		line, err := readBoundedLine(reader, s.maxLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		if trimmed[0] == '[' {
			_ = writeResp(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &RPCError{Code: CodeInvalidRequest, Message: "JSON-RPC batch requests are not supported"},
			})
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal(trimmed, &env); err != nil {
			_ = writeResp(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &RPCError{Code: CodeParseError, Message: "invalid JSON-RPC frame"},
			})
			continue
		}
		if env.JSONRPC != "2.0" || strings.TrimSpace(env.Method) == "" {
			if len(env.ID) > 0 {
				_ = writeResp(rpcResponse{
					JSONRPC: "2.0",
					ID:      env.ID,
					Error:   &RPCError{Code: CodeInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
				})
			}
			continue
		}

		// JSON-RPC notification (no id): never send a response.
		if len(env.ID) == 0 {
			if env.Method == "notifications/initialized" {
				initializedOnce.Do(func() { close(initialized) })
			}
			if env.Method == "notifications/cancelled" {
				if key, ok := extractCancelledRequestKey(env.Params); ok {
					cancelByID(key)
				}
			}
			continue
		}

		// Acquire concurrency slot bounded by connection cancellation.
		select {
		case sem <- struct{}{}:
		case <-connCtx.Done():
			return connCtx.Err()
		}

		reqID := bytes.Clone(env.ID)
		reqKey := normalizeIDKey(reqID)
		reqCtx, reqCancel := context.WithCancel(connCtx)
		if !registerCancel(reqKey, reqCancel) {
			reqCancel()
			<-sem
			_ = writeResp(rpcResponse{
				JSONRPC: "2.0",
				ID:      reqID,
				Error:   &RPCError{Code: CodeInvalidRequest, Message: "duplicate in-flight JSON-RPC request id"},
			})
			continue
		}

		wg.Add(1)
		go func(method string, params json.RawMessage, id json.RawMessage, key string, rCtx context.Context, rCancel context.CancelFunc) {
			defer wg.Done()
			defer func() {
				unregisterCancel(key)
				rCancel()
				<-sem
			}()
			resp := s.dispatchRequest(rCtx, method, params, id)
			// If connection context is already canceled, best-effort write error is ignored.
			_ = writeResp(resp)
		}(env.Method, bytes.Clone(env.Params), reqID, reqKey, reqCtx, reqCancel)
	}
}

func (s *Server) dispatchRequest(ctx context.Context, method string, params json.RawMessage, id json.RawMessage) rpcResponse {
	switch method {
	case "initialize":
		return s.handleInitialize(params, id)
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{}}
	case "tools/list":
		if s.handler == nil {
			return rpcResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: CodeInternalError, Message: "mcp handler not configured"}}
		}
		tools, err := s.handler.ListTools(ctx)
		if err != nil {
			return errorResponse(id, err)
		}
		if tools == nil {
			tools = []ToolDefinition{}
		}
		return rpcResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{"tools": tools}}
	case "tools/call":
		if s.handler == nil {
			return rpcResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: CodeInternalError, Message: "mcp handler not configured"}}
		}
		var callParams CallToolParams
		if len(params) == 0 || json.Unmarshal(params, &callParams) != nil || strings.TrimSpace(callParams.Name) == "" {
			return rpcResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: CodeInvalidParams, Message: "tools/call requires a non-empty tool name"}}
		}
		res, err := s.handler.CallTool(ctx, callParams)
		if err != nil {
			return errorResponse(id, err)
		}
		if res.Content == nil {
			res.Content = []ContentItem{}
		}
		return rpcResponse{JSONRPC: "2.0", ID: id, Result: res}
	default:
		// Includes pre-initialize probes like server/discover as well as
		// unsupported optional MCP surfaces (resources/list, prompts/list).
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &RPCError{Code: CodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", method)},
		}
	}
}

func (s *Server) handleInitialize(params json.RawMessage, id json.RawMessage) rpcResponse {
	var initParams struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 {
		_ = json.Unmarshal(params, &initParams)
	}
	negotiated := negotiateProtocolVersion(initParams.ProtocolVersion)
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"protocolVersion": negotiated,
			"capabilities": map[string]any{
				"tools": toolsCapability(s.toolsChanged != nil),
			},
			"serverInfo": s.info,
		},
	}
}

func toolsCapability(listChanged bool) map[string]any {
	if listChanged {
		return map[string]any{"listChanged": true}
	}
	return map[string]any{}
}

// negotiateProtocolVersion follows MCP version negotiation: honor an explicitly
// supported older version (2024-11-05), otherwise reply with ProtocolVersionLatest
// (2025-03-26) even when the client proposes a newer version such as 2025-06-18
// or 2025-11-25.
func negotiateProtocolVersion(requested string) string {
	switch strings.TrimSpace(requested) {
	case ProtocolVersionLegacy:
		return ProtocolVersionLegacy
	default:
		return ProtocolVersionLatest
	}
}

func errorResponse(id json.RawMessage, err error) rpcResponse {
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) && rpcErr != nil {
		return rpcResponse{JSONRPC: "2.0", ID: id, Error: rpcErr}
	}
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &RPCError{Code: CodeInternalError, Message: err.Error()},
	}
}

func extractCancelledRequestKey(params json.RawMessage) (string, bool) {
	if len(params) == 0 {
		return "", false
	}
	var payload struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if err := json.Unmarshal(params, &payload); err != nil || len(payload.RequestID) == 0 {
		return "", false
	}
	return normalizeIDKey(payload.RequestID), true
}

func normalizeIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return "s:" + s
	}
	return "r:" + string(trimmed)
}

// readBoundedLine reads one '\n'-delimited line up to maxBytes. If the line
// exceeds maxBytes it returns ErrLineTooLong immediately so the caller closes
// the connection without attempting to resync the framing stream.
func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > maxBytes {
			return nil, ErrLineTooLong
		}
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(buf) > 0 {
			return buf, nil
		}
		return nil, err
	}
}

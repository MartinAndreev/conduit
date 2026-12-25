package pminfra

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const maxMCPHTTPResponseBytes = 2 * 1024 * 1024

// MCPToolCallResult holds the decoded response of a remote MCP tools/call invocation.
type MCPToolCallResult struct {
	Text              string
	StructuredContent json.RawMessage
	IsError           bool
}

// StreamableMCPClient speaks Streamable HTTP MCP (JSON-RPC 2.0 over HTTP POST,
// supporting both application/json and text/event-stream SSE responses as well as
// Mcp-Session-Id session tracking) for remote OAuth MCP servers such as
// https://mcp.linear.app/mcp and https://mcp.atlassian.com/v1/mcp.
type StreamableMCPClient struct {
	client *http.Client
	nextID atomic.Int64

	mu       sync.Mutex
	sessions map[string]string // key: endpoint + "\x00" + sha256(token) -> Mcp-Session-Id
}

// NewStreamableMCPClient constructs a Streamable HTTP MCP client.
func NewStreamableMCPClient(client *http.Client) *StreamableMCPClient {
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return &StreamableMCPClient{
		client:   client,
		sessions: make(map[string]string),
	}
}

// CallTool invokes a remote MCP tool over Streamable HTTP, automatically
// establishing or refreshing the MCP session if required.
func (c *StreamableMCPClient) CallTool(
	ctx context.Context,
	endpoint string,
	token string,
	toolName string,
	args map[string]any,
) (MCPToolCallResult, error) {
	ep := strings.TrimSpace(endpoint)
	tok := stripBearerPrefix(token)
	if ep == "" || tok == "" {
		return MCPToolCallResult{}, errors.New("mcp endpoint and bearer token are required")
	}
	if args == nil {
		args = map[string]any{}
	}

	sessID, err := c.ensureSession(ctx, ep, tok)
	if err != nil {
		return MCPToolCallResult{}, err
	}

	res, status, err := c.doToolCall(ctx, ep, tok, sessID, toolName, args)
	if err != nil && (status == http.StatusNotFound || status == http.StatusGone) {
		// Remote MCP session expired — clear cached session ID and re-initialize once.
		c.clearSession(ep, tok)
		if newSID, ierr := c.ensureSession(ctx, ep, tok); ierr == nil {
			res, _, err = c.doToolCall(ctx, ep, tok, newSID, toolName, args)
		}
	}
	return res, err
}

func (c *StreamableMCPClient) sessionKey(endpoint, token string) string {
	sum := sha256.Sum256([]byte(token))
	return endpoint + "\x00" + hex.EncodeToString(sum[:8])
}

func (c *StreamableMCPClient) clearSession(endpoint, token string) {
	key := c.sessionKey(endpoint, token)
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		delete(c.sessions, key)
		return nil
	})
}

func (c *StreamableMCPClient) ensureSession(ctx context.Context, endpoint, token string) (string, error) {
	key := c.sessionKey(endpoint, token)
	var cached string
	var found bool
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		cached, found = c.sessions[key]
		return nil
	})
	if found {
		return cached, nil
	}

	rpcBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID.Add(1),
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo": map[string]string{
				"name":    "conduit",
				"version": "1.0.0",
			},
		},
	}
	_, sid, status, err := c.postRPC(ctx, endpoint, token, "", rpcBody)
	if err != nil {
		return "", fmt.Errorf("mcp initialize failed (HTTP %d): %w", status, err)
	}
	_ = lockscope.WithMutexLock(&c.mu, func() error {
		if c.sessions == nil {
			c.sessions = make(map[string]string)
		}
		// Cache even empty sid (stateless servers like mcp.linear.app don't issue Mcp-Session-Id).
		c.sessions[key] = sid
		return nil
	})
	return sid, nil
}

func (c *StreamableMCPClient) doToolCall(
	ctx context.Context,
	endpoint, token, sessionID, toolName string,
	args map[string]any,
) (MCPToolCallResult, int, error) {
	rpcBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.nextID.Add(1),
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	env, newSID, status, err := c.postRPC(ctx, endpoint, token, sessionID, rpcBody)
	if err != nil {
		return MCPToolCallResult{}, status, err
	}
	if newSID != "" && newSID != sessionID {
		key := c.sessionKey(endpoint, token)
		_ = lockscope.WithMutexLock(&c.mu, func() error {
			if c.sessions == nil {
				c.sessions = make(map[string]string)
			}
			c.sessions[key] = newSID
			return nil
		})
	}
	if env.Error != nil {
		return MCPToolCallResult{}, status, fmt.Errorf("mcp tool %s error (%d): %s", toolName, env.Error.Code, redactShortMessage(env.Error.Message, token))
	}

	var toolResult struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if err := json.Unmarshal(env.Result, &toolResult); err != nil {
		return MCPToolCallResult{}, status, fmt.Errorf("decode mcp tool %s result: %w", toolName, err)
	}

	var texts []string
	for _, block := range toolResult.Content {
		if strings.TrimSpace(block.Text) != "" {
			texts = append(texts, block.Text)
		}
	}
	joined := strings.Join(texts, "\n")
	out := MCPToolCallResult{
		Text:              joined,
		StructuredContent: toolResult.StructuredContent,
		IsError:           toolResult.IsError,
	}
	if toolResult.IsError {
		msg := joined
		if msg == "" {
			msg = "remote MCP tool returned error"
		}
		return out, status, fmt.Errorf("mcp tool %s failed: %s", toolName, redactShortMessage(msg, token))
	}
	return out, status, nil
}

type mcpRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *StreamableMCPClient) postRPC(
	ctx context.Context,
	endpoint, token, sessionID string,
	payload map[string]any,
) (mcpRPCEnvelope, string, int, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return mcpRPCEnvelope{}, "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return mcpRPCEnvelope{}, "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "conduit-mcp/1.0")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return mcpRPCEnvelope{}, "", 0, fmt.Errorf("mcp HTTP request failed: %s", redactShortMessage(err.Error(), token))
	}
	defer resp.Body.Close()

	sid := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id"))
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPHTTPResponseBytes))
	if err != nil {
		return mcpRPCEnvelope{}, sid, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mcpRPCEnvelope{}, sid, resp.StatusCode, fmt.Errorf("mcp HTTP status %d: %s", resp.StatusCode, redactShortMessage(strings.TrimSpace(string(raw)), token))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("event:")) || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("data:")) {
		env, perr := parseSSERPCEnvelope(raw)
		if perr != nil {
			return mcpRPCEnvelope{}, sid, resp.StatusCode, perr
		}
		return env, sid, resp.StatusCode, nil
	}

	var env mcpRPCEnvelope
	if err := json.Unmarshal(bytes.TrimSpace(raw), &env); err != nil {
		return mcpRPCEnvelope{}, sid, resp.StatusCode, fmt.Errorf("decode mcp JSON-RPC response: %w", err)
	}
	return env, sid, resp.StatusCode, nil
}

func parseSSERPCEnvelope(raw []byte) (mcpRPCEnvelope, error) {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), maxMCPHTTPResponseBytes)
	var last mcpRPCEnvelope
	var found bool
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var env mcpRPCEnvelope
		if err := json.Unmarshal([]byte(data), &env); err == nil && (len(env.Result) > 0 || env.Error != nil) {
			last = env
			found = true
		}
	}
	if !found {
		return mcpRPCEnvelope{}, errors.New("mcp SSE response contained no JSON-RPC result")
	}
	return last, nil
}

func stripBearerPrefix(token string) string {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "bearer ") {
		return strings.TrimSpace(trimmed[7:])
	}
	return trimmed
}

package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

type stubHandler struct {
	listFn func(context.Context) ([]ToolDefinition, error)
	callFn func(context.Context, CallToolParams) (CallToolResult, error)
}

func (h stubHandler) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	if h.listFn != nil {
		return h.listFn(ctx)
	}
	return []ToolDefinition{{Name: "conduit_read_todo", InputSchema: json.RawMessage(`{"type":"object"}`)}}, nil
}

func (h stubHandler) CallTool(ctx context.Context, params CallToolParams) (CallToolResult, error) {
	if h.callFn != nil {
		return h.callFn(ctx, params)
	}
	return CallToolResult{Content: []ContentItem{{Type: "text", Text: "ok"}}}, nil
}

func TestServerHandshakeDiscoverVersionNegotiationAndNotifications(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	srv := NewServer(stubHandler{}, Options{Info: ServerInfo{Name: "conduit", Version: "test"}})
	done := make(chan error, 1)
	go func() { done <- srv.ServeConn(context.Background(), c2) }()

	readResp := func(r *bufio.Reader) map[string]any {
		t.Helper()
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("decode response %q: %v", string(line), err)
		}
		return m
	}

	r := bufio.NewReader(c1)

	// 1. Pre-initialize server/discover probe (sent by Claude, OpenCode, Agy) must return -32601 without closing conn.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":"discover-1","method":"server/discover","params":{}}`+"\n")
	disc := readResp(r)
	if disc["id"] != "discover-1" {
		t.Fatalf("unexpected id: %v", disc["id"])
	}
	errObj := disc["error"].(map[string]any)
	if int(errObj["code"].(float64)) != CodeMethodNotFound {
		t.Fatalf("expected -32601 for server/discover, got %v", errObj)
	}

	// 2. Initialize with newer client protocol version (2025-11-25) negotiates cleanly to 2025-03-26.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`+"\n")
	initResp := readResp(r)
	resObj := initResp["result"].(map[string]any)
	if resObj["protocolVersion"] != ProtocolVersionLatest {
		t.Fatalf("expected %s, got %v", ProtocolVersionLatest, resObj["protocolVersion"])
	}

	// 3. Notification (no id) must produce NO response, followed by ping.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n")
	pingResp := readResp(r)
	if int(pingResp["id"].(float64)) != 2 {
		t.Fatalf("expected ping response id=2 (notification must not respond), got %v", pingResp)
	}

	// 4. Unknown optional MCP method (resources/list) returns -32601.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":3,"method":"resources/list"}`+"\n")
	resList := readResp(r)
	if int(resList["error"].(map[string]any)["code"].(float64)) != CodeMethodNotFound {
		t.Fatalf("expected -32601 for resources/list, got %v", resList)
	}

	// 5. Batch array returns -32600.
	_, _ = io.WriteString(c1, `[{"jsonrpc":"2.0","id":4,"method":"ping"}]`+"\n")
	batchResp := readResp(r)
	if int(batchResp["error"].(map[string]any)["code"].(float64)) != CodeInvalidRequest {
		t.Fatalf("expected -32600 for batch, got %v", batchResp)
	}

	_ = c1.Close()
	if err := <-done; err != nil {
		t.Fatalf("ServeConn returned error on clean EOF: %v", err)
	}
}

func TestServerNotificationsCancelledAbortsInFlightCall(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	started := make(chan struct{})
	cancelled := make(chan struct{})

	srv := NewServer(stubHandler{
		callFn: func(ctx context.Context, _ CallToolParams) (CallToolResult, error) {
			close(started)
			<-ctx.Done()
			close(cancelled)
			return CallToolResult{}, &RPCError{Code: -32000, Message: "cancelled"}
		},
	}, Options{})
	done := make(chan error, 1)
	go func() { done <- srv.ServeConn(context.Background(), c2) }()

	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":"call-99","method":"tools/call","params":{"name":"slow_tool","arguments":{}}}`+"\n")
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not start")
	}

	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"call-99"}}`+"\n")
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("notifications/cancelled did not cancel in-flight tool handler")
	}

	r := bufio.NewReader(c1)
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("read cancelled call response: %v", err)
	}
	if !strings.Contains(line, `"call-99"`) {
		t.Fatalf("unexpected response line: %s", line)
	}
	_ = c1.Close()
	<-done
}

func TestServerOversizedLineClosesConnectionImmediately(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	srv := NewServer(stubHandler{}, Options{MaxLineBytes: 128})
	done := make(chan error, 1)
	go func() { done <- srv.ServeConn(context.Background(), c2) }()

	oversized := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("x", 256) + `"}}` + "\n"
	_, _ = io.WriteString(c1, oversized)

	err := <-done
	if !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("expected ErrLineTooLong, got %v", err)
	}
}

func TestServerRejectsDuplicateInFlightRequestIDWithoutEvictingOriginalCancel(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	started := make(chan struct{})
	cancelled := make(chan struct{})
	srv := NewServer(stubHandler{
		callFn: func(ctx context.Context, _ CallToolParams) (CallToolResult, error) {
			select {
			case <-started:
			default:
				close(started)
			}
			<-ctx.Done()
			select {
			case <-cancelled:
			default:
				close(cancelled)
			}
			return CallToolResult{}, &RPCError{Code: -32000, Message: "cancelled"}
		},
	}, Options{})
	done := make(chan error, 1)
	go func() { done <- srv.ServeConn(context.Background(), c2) }()

	// First request with id="dup-1" blocks in flight.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":"dup-1","method":"tools/call","params":{"name":"slow","arguments":{}}}`+"\n")
	<-started

	// Duplicate request with same id="dup-1" must be rejected with -32600 without evicting first request's cancel.
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","id":"dup-1","method":"tools/call","params":{"name":"slow","arguments":{}}}`+"\n")
	r := bufio.NewReader(c1)
	dupLine, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("read duplicate response: %v", err)
	}
	if !strings.Contains(dupLine, `-32600`) {
		t.Fatalf("expected -32600 for duplicate in-flight id, got %s", dupLine)
	}

	// Now notifications/cancelled for "dup-1" must still cancel the first request!
	_, _ = io.WriteString(c1, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"dup-1"}}`+"\n")
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("duplicate request evicted original cancel handle!")
	}
	_, _ = r.ReadString('\n')
	_ = c1.Close()
	<-done
}

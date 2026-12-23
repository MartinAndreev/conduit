package browserinfra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

type cdpRequest struct {
	ID        int64  `json:"id"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func (e *cdpError) Error() string {
	if e.Data != "" {
		return fmt.Sprintf("cdp error %d: %s (%s)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message)
}

type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
}

type cdpCallResult struct {
	raw json.RawMessage
	err error
}

// EventHandler receives CDP events for a specific flat sessionId (or "" for browser-level).
type EventHandler func(method string, params json.RawMessage)

// CDPClient is a lightweight, concurrency-safe Chrome DevTools Protocol client
// over github.com/coder/websocket supporting flattened multi-tab sessions.
type CDPClient struct {
	conn      *websocket.Conn
	writeMu   sync.Mutex
	nextID    atomic.Int64
	mu        sync.Mutex
	pending   map[int64]chan cdpCallResult
	handlers  map[string]EventHandler
	closed    bool
	closeOnce sync.Once
	done      chan struct{}
}

// DialCDP connects to a Chromium DevTools WebSocket endpoint.
func DialCDP(ctx context.Context, wsURL string) (*CDPClient, error) {
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("dial cdp websocket: %w", err)
	}
	// Allow large base64 PNG screenshots & screencast frames (up to 32 MiB).
	conn.SetReadLimit(32 * 1024 * 1024)

	c := &CDPClient{
		conn:     conn,
		pending:  make(map[int64]chan cdpCallResult),
		handlers: make(map[string]EventHandler),
		done:     make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

// RegisterSessionHandler installs an event callback for sessionID.
func (c *CDPClient) RegisterSessionHandler(sessionID string, h EventHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h == nil {
		delete(c.handlers, sessionID)
		return
	}
	c.handlers[sessionID] = h
}

// Send writes a CDP command without waiting for its reply (ideal for high-frequency
// pointer move / wheel events so head-of-line round-trips never cause input lag).
func (c *CDPClient) Send(ctx context.Context, sessionID, method string, params any) error {
	id := c.nextID.Add(1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("cdp client is closed")
	}
	c.mu.Unlock()

	payload, err := json.Marshal(cdpRequest{
		ID:        id,
		Method:    method,
		Params:    params,
		SessionID: sessionID,
	})
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	writeErr := c.conn.Write(ctx, websocket.MessageText, payload)
	c.writeMu.Unlock()
	return writeErr
}

// Call invokes a CDP method on the given sessionID ("" for browser-level).
func (c *CDPClient) Call(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan cdpCallResult, 1)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("cdp client is closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()

	payload, err := json.Marshal(cdpRequest{
		ID:        id,
		Method:    method,
		Params:    params,
		SessionID: sessionID,
	})
	if err != nil {
		c.dropPending(id)
		return nil, err
	}

	c.writeMu.Lock()
	writeErr := c.conn.Write(ctx, websocket.MessageText, payload)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.dropPending(id)
		return nil, fmt.Errorf("cdp write %s: %w", method, writeErr)
	}

	select {
	case res := <-ch:
		return res.raw, res.err
	case <-ctx.Done():
		c.dropPending(id)
		return nil, ctx.Err()
	case <-c.done:
		return nil, errors.New("cdp connection closed")
	}
}

func (c *CDPClient) dropPending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *CDPClient) readLoop() {
	defer func() {
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			ch <- cdpCallResult{err: errors.New("cdp connection closed")}
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.done)
	}()

	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			ch := c.pending[msg.ID]
			delete(c.pending, msg.ID)
			c.mu.Unlock()
			if ch != nil {
				if msg.Error != nil {
					ch <- cdpCallResult{err: msg.Error}
				} else {
					ch <- cdpCallResult{raw: msg.Result}
				}
			}
			continue
		}
		if msg.Method != "" {
			c.mu.Lock()
			handler := c.handlers[msg.SessionID]
			c.mu.Unlock()
			if handler != nil {
				handler(msg.Method, msg.Params)
			}
		}
	}
}

// Close tears down the underlying WebSocket connection idempotently.
func (c *CDPClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = c.conn.Close(websocket.StatusNormalClosure, "closing")
	})
	<-c.done
	return err
}

// Done closes when the CDP connection terminates.
func (c *CDPClient) Done() <-chan struct{} {
	return c.done
}

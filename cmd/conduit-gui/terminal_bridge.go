//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/presentation/gui/views"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type activeTerminalConn struct {
	cancel context.CancelFunc
	sendCh chan map[string]any
}

// terminalWSBridge maintains native Go bidirectional WebSocket streams to
// /api/v1/terminals/{id}/ws and forwards frames into Wails WKWebView via
// runtime.EventsEmit("terminal:frame", ...) with sub-millisecond latency.
type terminalWSBridge struct {
	resolveBoot func() views.BootstrapConfig
	httpClient  *http.Client

	mu     sync.Mutex
	appCtx context.Context
	conns  map[string]*activeTerminalConn
}

func newTerminalWSBridge(resolveBoot func() views.BootstrapConfig) *terminalWSBridge {
	return &terminalWSBridge{
		resolveBoot: resolveBoot,
		httpClient:  &http.Client{Timeout: 4 * time.Second},
		conns:       make(map[string]*activeTerminalConn),
	}
}

func (b *terminalWSBridge) SetContext(ctx context.Context) {
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.appCtx = ctx
		return nil
	})
}

func (b *terminalWSBridge) StopAll() {
	var cancels []context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		for id, c := range b.conns {
			cancels = append(cancels, c.cancel)
			delete(b.conns, id)
		}
		return nil
	})
	for _, fn := range cancels {
		fn()
	}
}

func (b *terminalWSBridge) Attach(terminalID string) error {
	terminalID = strings.TrimSpace(terminalID)
	if terminalID == "" {
		return fmt.Errorf("terminal_id is required")
	}
	var appCtx context.Context
	var prevCancel context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		appCtx = b.appCtx
		if prev, ok := b.conns[terminalID]; ok {
			prevCancel = prev.cancel
			delete(b.conns, terminalID)
		}
		return nil
	})
	if prevCancel != nil {
		prevCancel()
	}
	if appCtx == nil {
		appCtx = context.Background()
	}

	connCtx, cancel := context.WithCancel(appCtx)
	sendCh := make(chan map[string]any, 256)
	entry := &activeTerminalConn{cancel: cancel, sendCh: sendCh}
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.conns[terminalID] = entry
		return nil
	})

	go b.runStream(connCtx, terminalID, entry)
	return nil
}

func (b *terminalWSBridge) Detach(terminalID string) {
	terminalID = strings.TrimSpace(terminalID)
	var cancel context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if entry, ok := b.conns[terminalID]; ok {
			cancel = entry.cancel
			delete(b.conns, terminalID)
		}
		return nil
	})
	if cancel != nil {
		cancel()
	}
}

func (b *terminalWSBridge) Write(terminalID, data string) error {
	return b.enqueue(terminalID, map[string]any{
		"type": "input",
		"data": data,
	})
}

func (b *terminalWSBridge) Resize(terminalID string, cols, rows int) error {
	return b.enqueue(terminalID, map[string]any{
		"type": "resize",
		"cols": cols,
		"rows": rows,
	})
}

func (b *terminalWSBridge) enqueue(terminalID string, msg map[string]any) error {
	var ch chan map[string]any
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if entry, ok := b.conns[terminalID]; ok {
			ch = entry.sendCh
		}
		return nil
	})
	if ch == nil {
		return fmt.Errorf("terminal %s is not attached", terminalID)
	}
	select {
	case ch <- msg:
		return nil
	default:
		return fmt.Errorf("terminal %s input buffer full", terminalID)
	}
}

func (b *terminalWSBridge) emitFrame(payload map[string]any) {
	var appCtx context.Context
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		appCtx = b.appCtx
		return nil
	})
	if appCtx != nil {
		runtime.EventsEmit(appCtx, "terminal:frame", payload)
	}
}

func (b *terminalWSBridge) runStream(ctx context.Context, terminalID string, entry *activeTerminalConn) {
	defer func() {
		_ = lockscope.WithMutexLock(&b.mu, func() error {
			if cur, ok := b.conns[terminalID]; ok && cur == entry {
				delete(b.conns, terminalID)
			}
			return nil
		})
	}()

	boot := b.resolveBoot()
	baseURL := strings.TrimRight(strings.TrimSpace(boot.HTTPURL), "/")
	if baseURL == "" {
		return
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/ws-tickets", nil)
	if err != nil {
		return
	}
	if boot.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+boot.AuthToken)
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return
	}
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&ticketResp)
	_ = resp.Body.Close()
	if ticketResp.Ticket == "" {
		return
	}

	wsURL := strings.Replace(baseURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	q := url.Values{}
	q.Set("ticket", ticketResp.Ticket)

	conn, _, err := websocket.Dial(ctx, wsURL+"/api/v1/terminals/"+url.PathEscape(terminalID)+"/ws?"+q.Encode(), nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(4 * 1024 * 1024)
	defer conn.CloseNow()

	writeCtx, cancelWrite := context.WithCancel(ctx)
	defer cancelWrite()
	go func() {
		for {
			select {
			case <-writeCtx.Done():
				return
			case msg := <-entry.sendCh:
				wCtx, cancel := context.WithTimeout(writeCtx, 3*time.Second)
				werr := wsjson.Write(wCtx, conn, msg)
				cancel()
				if werr != nil {
					cancelWrite()
					return
				}
			}
		}
	}()

	for {
		_, data, rerr := conn.Read(writeCtx)
		if rerr != nil {
			return
		}
		var parsed map[string]any
		if json.Unmarshal(data, &parsed) == nil {
			b.emitFrame(parsed)
		}
	}
}

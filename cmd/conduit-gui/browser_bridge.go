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

type activeBrowserConn struct {
	cancel context.CancelFunc
	sendCh chan map[string]any
}

// browserWSBridge maintains native Go bidirectional WebSocket streams to
// /api/v1/browser/tabs/{tabId}/ws and forwards live JPEG screencast frames into
// Wails WKWebView via runtime.EventsEmit("browser:frame", ...).
type browserWSBridge struct {
	resolveBoot func() views.BootstrapConfig
	httpClient  *http.Client

	mu     sync.Mutex
	appCtx context.Context
	conns  map[string]*activeBrowserConn
}

func newBrowserWSBridge(resolveBoot func() views.BootstrapConfig) *browserWSBridge {
	return &browserWSBridge{
		resolveBoot: resolveBoot,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
		conns:       make(map[string]*activeBrowserConn),
	}
}

func (b *browserWSBridge) SetContext(ctx context.Context) {
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.appCtx = ctx
		return nil
	})
}

func (b *browserWSBridge) StopAll() {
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

func (b *browserWSBridge) Attach(tabID string) error {
	tabID = strings.TrimSpace(tabID)
	if tabID == "" {
		return fmt.Errorf("tab_id is required")
	}
	var appCtx context.Context
	var prevCancel context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		appCtx = b.appCtx
		if prev, ok := b.conns[tabID]; ok {
			prevCancel = prev.cancel
			delete(b.conns, tabID)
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
	sendCh := make(chan map[string]any, 128)
	entry := &activeBrowserConn{cancel: cancel, sendCh: sendCh}
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.conns[tabID] = entry
		return nil
	})

	go b.runStream(connCtx, tabID, entry)
	return nil
}

func (b *browserWSBridge) Detach(tabID string) {
	tabID = strings.TrimSpace(tabID)
	var cancel context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if entry, ok := b.conns[tabID]; ok {
			cancel = entry.cancel
			delete(b.conns, tabID)
		}
		return nil
	})
	if cancel != nil {
		cancel()
	}
}

func (b *browserWSBridge) SendInput(tabID string, event map[string]any) error {
	return b.enqueue(tabID, map[string]any{
		"type":  "input",
		"event": event,
	})
}

func (b *browserWSBridge) Resize(tabID string, width, height int) error {
	return b.enqueue(tabID, map[string]any{
		"type":   "resize",
		"width":  width,
		"height": height,
	})
}

func (b *browserWSBridge) enqueue(tabID string, msg map[string]any) error {
	var ch chan map[string]any
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if entry, ok := b.conns[tabID]; ok {
			ch = entry.sendCh
		}
		return nil
	})
	if ch == nil {
		return fmt.Errorf("browser tab %s is not attached", tabID)
	}
	select {
	case ch <- msg:
		return nil
	default:
		return fmt.Errorf("browser tab %s input buffer full", tabID)
	}
}

func (b *browserWSBridge) emitFrame(payload map[string]any) {
	var appCtx context.Context
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		appCtx = b.appCtx
		return nil
	})
	if appCtx != nil {
		runtime.EventsEmit(appCtx, "browser:frame", payload)
	}
}

func (b *browserWSBridge) runStream(ctx context.Context, tabID string, entry *activeBrowserConn) {
	defer func() {
		_ = lockscope.WithMutexLock(&b.mu, func() error {
			if cur, ok := b.conns[tabID]; ok && cur == entry {
				delete(b.conns, tabID)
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

	conn, _, err := websocket.Dial(ctx, wsURL+"/api/v1/browser/tabs/"+url.PathEscape(tabID)+"/ws?"+q.Encode(), nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 * 1024 * 1024)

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

	// Dedicated 1-slot latest-frame emitter: drops superseded frames so WKWebView
	// never builds up frame backlog / rubber-banding lag.
	latestFrameCh := make(chan map[string]any, 1)
	go func() {
		for {
			select {
			case <-writeCtx.Done():
				return
			case frame := <-latestFrameCh:
				b.emitFrame(frame)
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
			select {
			case latestFrameCh <- parsed:
			default:
				select {
				case <-latestFrameCh:
				default:
				}
				select {
				case latestFrameCh <- parsed:
				default:
				}
			}
		}
	}
}

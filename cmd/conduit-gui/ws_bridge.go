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
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// daemonWSBridge maintains a native Go cursor-tracked WebSocket subscription to
// the local Conduit daemon and forwards state + envelopes into the Wails
// WKWebView via runtime.EventsEmit, avoiding macOS WKWebView custom-scheme WS
// restrictions completely.
type daemonWSBridge struct {
	resolveBoot func() views.BootstrapConfig

	mu           sync.Mutex
	appCtx       context.Context
	cancel       context.CancelFunc
	state        string
	lastCursor   uint64
	instanceID   string
	reconnectCh  chan struct{}
	httpClient   *http.Client
}

func newDaemonWSBridge(resolveBoot func() views.BootstrapConfig) *daemonWSBridge {
	return &daemonWSBridge{
		resolveBoot: resolveBoot,
		state:       "connecting",
		reconnectCh: make(chan struct{}, 1),
		httpClient:  &http.Client{Timeout: 4 * time.Second},
	}
}

func (b *daemonWSBridge) Start(appCtx context.Context) {
	ctx, cancel := context.WithCancel(appCtx)
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.appCtx = appCtx
		b.cancel = cancel
		return nil
	})
	go b.loop(ctx)
}

func (b *daemonWSBridge) Stop() {
	var cancel context.CancelFunc
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		cancel = b.cancel
		b.cancel = nil
		b.state = "disconnected"
		return nil
	})
	if cancel != nil {
		cancel()
	}
}

func (b *daemonWSBridge) State() string {
	var st string
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		st = b.state
		return nil
	})
	return st
}

func (b *daemonWSBridge) TriggerReconnect() {
	select {
	case b.reconnectCh <- struct{}{}:
	default:
	}
}

func (b *daemonWSBridge) setState(next string) {
	var appCtx context.Context
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		b.state = next
		appCtx = b.appCtx
		return nil
	})
	if appCtx != nil {
		runtime.EventsEmit(appCtx, "daemon:ws_state", next)
	}
}

func (b *daemonWSBridge) emitEnvelope(raw json.RawMessage) {
	var appCtx context.Context
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		appCtx = b.appCtx
		return nil
	})
	if appCtx != nil {
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err == nil {
			runtime.EventsEmit(appCtx, "daemon:event", parsed)
		}
	}
}

func (b *daemonWSBridge) loop(ctx context.Context) {
	backoff := 400 * time.Millisecond
	first := true
	for {
		if ctx.Err() != nil {
			return
		}
		if first {
			b.setState("connecting")
			first = false
		} else {
			b.setState("reconnecting")
		}

		err := b.connectOnce(ctx)
		if ctx.Err() != nil {
			b.setState("disconnected")
			return
		}
		if err == nil {
			backoff = 400 * time.Millisecond
		}
		b.setState("reconnecting")

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			b.setState("disconnected")
			return
		case <-b.reconnectCh:
			timer.Stop()
			backoff = 400 * time.Millisecond
		case <-timer.C:
			backoff *= 2
			if backoff > 5*time.Second {
				backoff = 5 * time.Second
			}
		}
	}
}

func (b *daemonWSBridge) connectOnce(ctx context.Context) error {
	boot := b.resolveBoot()
	baseURL := strings.TrimRight(strings.TrimSpace(boot.HTTPURL), "/")
	if baseURL == "" {
		return fmt.Errorf("daemon URL unavailable")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/ws-tickets", nil)
	if err != nil {
		return err
	}
	if boot.AuthToken != "" {
		req.Header.Set("Authorization", "Bearer "+boot.AuthToken)
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("ws-tickets status %d", resp.StatusCode)
	}
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ticketResp); err != nil || ticketResp.Ticket == "" {
		return fmt.Errorf("invalid ws ticket response")
	}

	wsURL := strings.Replace(baseURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	q := url.Values{}
	q.Set("ticket", ticketResp.Ticket)
	_ = lockscope.WithMutexLock(&b.mu, func() error {
		if b.lastCursor > 0 {
			q.Set("after", fmt.Sprintf("%d", b.lastCursor))
		}
		if b.instanceID != "" {
			q.Set("instance_id", b.instanceID)
		}
		return nil
	})

	conn, _, err := websocket.Dial(ctx, wsURL+"/api/v1/events?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	// Raise read limit well above coder/websocket's 32 KiB default so large
	// chat/workbench event envelopes never poison the replay loop.
	conn.SetReadLimit(4 * 1024 * 1024)
	defer conn.CloseNow()

	b.setState("connected")

	// Allow TriggerReconnect to interrupt an active socket cleanly.
	connCtx, cancelConn := context.WithCancel(ctx)
	defer cancelConn()
	go func() {
		select {
		case <-b.reconnectCh:
			cancelConn()
		case <-connCtx.Done():
		}
	}()

	for {
		_, data, readErr := conn.Read(connCtx)
		if readErr != nil {
			return readErr
		}
		var meta struct {
			Kind       string         `json:"kind"`
			Cursor     uint64         `json:"cursor"`
			InstanceID string         `json:"instance_id"`
			Payload    map[string]any `json:"payload"`
		}
		if json.Unmarshal(data, &meta) == nil {
			_ = lockscope.WithMutexLock(&b.mu, func() error {
				if meta.InstanceID != "" {
					b.instanceID = meta.InstanceID
				}
				if meta.Cursor > b.lastCursor {
					b.lastCursor = meta.Cursor
				}
				if meta.Kind == "stream.hello" && b.lastCursor == 0 {
					if hc, ok := meta.Payload["head_cursor"].(float64); ok && hc > 0 {
						b.lastCursor = uint64(hc)
					}
				}
				return nil
			})
		}
		b.emitEnvelope(data)
	}
}

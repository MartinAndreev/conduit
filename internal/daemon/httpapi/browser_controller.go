package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domain "github.com/MartinAndreev/conduit/internal/browser"
	daemonDomain "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type createBrowserTabRequestDTO struct {
	ThreadID       string `json:"thread_id" validate:"omitempty,max=128"`
	IsolateThread  bool   `json:"isolate_thread"`
	URL            string `json:"url" validate:"omitempty,max=2048"`
	Width          int    `json:"width" validate:"omitempty,min=320,max=3840"`
	Height         int    `json:"height" validate:"omitempty,min=240,max=2160"`
	SharedWithBots *bool  `json:"shared_with_bots"`
}

type browserNavigateRequestDTO struct {
	URL string `json:"url" validate:"required,max=2048"`
}

type browserResizeRequestDTO struct {
	Width  int `json:"width" validate:"required,min=320,max=3840"`
	Height int `json:"height" validate:"required,min=240,max=2160"`
}

type browserWSClientMessage struct {
	Type   string             `json:"type"` // input, resize
	Event  *domain.InputEvent `json:"event,omitempty"`
	Width  int                `json:"width,omitempty"`
	Height int                `json:"height,omitempty"`
}

type browserWSServerFrame struct {
	Type     string       `json:"type"` // frame, closed
	TabID    domain.TabID `json:"tab_id"`
	Seq      uint64       `json:"seq,omitempty"`
	MimeType string       `json:"mime_type,omitempty"`
	Data     string       `json:"data,omitempty"`
	Width    int          `json:"width,omitempty"`
	Height   int          `json:"height,omitempty"`
}

type browserQueryController struct {
	server *Server
}

type browserCommandController struct {
	server *Server
}

func registerBrowserControllers(s *Server, mux *http.ServeMux) {
	q := browserQueryController{server: s}
	c := browserCommandController{server: s}

	mux.Handle("GET /api/v1/projects/{projectId}/browser/tabs", s.requireBearer(http.HandlerFunc(q.listTabs)))
	mux.Handle("GET /api/v1/browser/tabs/{tabId}", s.requireBearer(http.HandlerFunc(q.getTab)))
	mux.Handle("GET /api/v1/browser/tabs/{tabId}/logs", s.requireBearer(http.HandlerFunc(q.getLogs)))
	mux.Handle("GET /api/v1/browser/tabs/{tabId}/screenshot", s.requireBearer(http.HandlerFunc(q.getScreenshot)))
	mux.Handle("GET /api/v1/browser/tabs/{tabId}/hit-test", s.requireBearer(http.HandlerFunc(q.hitTest)))
	mux.Handle("GET /api/v1/browser/tabs/{tabId}/inspect-element", s.requireBearer(http.HandlerFunc(q.inspectElement)))
	mux.HandleFunc("GET /api/v1/browser/tabs/{tabId}/ws", q.streamTabWS)

	mux.Handle("POST /api/v1/projects/{projectId}/browser/tabs", s.requireBearer(http.HandlerFunc(c.createTab)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/navigate", s.requireBearer(http.HandlerFunc(c.navigate)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/back", s.requireBearer(http.HandlerFunc(c.back)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/forward", s.requireBearer(http.HandlerFunc(c.forward)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/reload", s.requireBearer(http.HandlerFunc(c.reload)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/resize", s.requireBearer(http.HandlerFunc(c.resize)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/input", s.requireBearer(http.HandlerFunc(c.dispatchInput)))
	mux.Handle("POST /api/v1/browser/tabs/{tabId}/clear-data", s.requireBearer(http.HandlerFunc(c.clearData)))
	mux.Handle("DELETE /api/v1/browser/tabs/{tabId}", s.requireBearer(http.HandlerFunc(c.closeTab)))
}

func (c browserQueryController) listTabs(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	tabs := svc.ListTabs(r.Context(), appbrowser.ListTabsFilter{
		ProjectID: r.PathValue("projectId"),
		ThreadID:  strings.TrimSpace(r.URL.Query().Get("thread_id")),
		Actor:     domain.ActorHuman,
	})
	writeJSON(w, http.StatusOK, map[string]any{"tabs": tabs})
}

func (c browserQueryController) getTab(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	tab, err := svc.GetTab(r.Context(), humanTabScope(r))
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserQueryController) getLogs(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 250 {
			limit = n
		}
	}
	snap, err := svc.Logs(r.Context(), humanTabScope(r), limit)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (c browserQueryController) getScreenshot(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	fullPage := r.URL.Query().Get("full_page") == "true" || r.URL.Query().Get("full_page") == "1"
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format != "jpeg" {
		format = "png"
	}
	shot, err := svc.Screenshot(r.Context(), humanTabScope(r), fullPage, format)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, shot)
}

func (c browserQueryController) hitTest(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	q := r.URL.Query()
	x, _ := strconv.ParseFloat(q.Get("x"), 64)
	y, _ := strconv.ParseFloat(q.Get("y"), 64)
	res, err := svc.HitTest(r.Context(), humanTabScope(r), x, y)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c browserQueryController) inspectElement(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	q := r.URL.Query()
	x, _ := strconv.ParseFloat(q.Get("x"), 64)
	y, _ := strconv.ParseFloat(q.Get("y"), 64)
	res, err := svc.InspectElement(r.Context(), humanTabScope(r), x, y)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c browserCommandController) createTab(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	var req createBrowserTabRequestDTO
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeAndValidateJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
	}
	tab, err := svc.CreateTab(r.Context(), appbrowser.CreateTabRequest{
		ProjectID:      r.PathValue("projectId"),
		ThreadID:       req.ThreadID,
		IsolateThread:  req.IsolateThread,
		URL:            req.URL,
		Width:          req.Width,
		Height:         req.Height,
		SharedWithBots: req.SharedWithBots,
		Actor:          domain.ActorHuman,
	})
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tab": tab})
}

func (c browserCommandController) navigate(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	var req browserNavigateRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	tab, err := svc.Navigate(r.Context(), humanTabScope(r), req.URL)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserCommandController) back(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	tab, err := svc.Back(r.Context(), humanTabScope(r))
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserCommandController) forward(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	tab, err := svc.Forward(r.Context(), humanTabScope(r))
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserCommandController) reload(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	tab, err := svc.Reload(r.Context(), humanTabScope(r))
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserCommandController) resize(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	var req browserResizeRequestDTO
	if err := decodeAndValidateJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	tab, err := svc.Resize(r.Context(), humanTabScope(r), req.Width, req.Height)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tab": tab})
}

func (c browserCommandController) dispatchInput(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	var ev domain.InputEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&ev); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := svc.DispatchInput(r.Context(), humanTabScope(r), ev); err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (c browserCommandController) clearData(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	if err := svc.ClearBrowsingData(r.Context(), humanTabScope(r)); err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (c browserCommandController) closeTab(w http.ResponseWriter, r *http.Request) {
	svc := c.server.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	closeCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := svc.CloseTab(closeCtx, humanTabScope(r)); err != nil {
		writeBrowserError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"closed": true})
}

func (c browserQueryController) streamTabWS(w http.ResponseWriter, r *http.Request) {
	s := c.server
	svc := s.service.Browser()
	if svc == nil {
		writeError(w, http.StatusServiceUnavailable, "browser_unavailable", appdaemon.ErrBrowserUnavailable.Error())
		return
	}
	if decision := s.authenticateWS(r); decision.Kind != rules.AuthAllowed {
		writeError(w, http.StatusUnauthorized, "unauthorized", decision.Reason)
		return
	}
	if rawOrigin := strings.TrimSpace(r.Header.Get("Origin")); rawOrigin != "" && rawOrigin != "null" && !s.isAllowedOrigin(rawOrigin) {
		writeError(w, http.StatusForbidden, "origin_not_allowed", "websocket origin is not allowed")
		return
	}
	if err := lockscope.WithMutexLock(&s.mu, func() error {
		if s.shuttingDn {
			return daemonDomain.ErrDraining
		}
		s.wsWG.Add(1)
		return nil
	}); err != nil {
		writeError(w, http.StatusServiceUnavailable, "draining", err.Error())
		return
	}
	defer s.wsWG.Done()

	scope := humanTabScope(r)
	framesCh, unsub, err := svc.SubscribeFrames(r.Context(), scope)
	if err != nil {
		writeBrowserError(w, err)
		return
	}
	defer unsub()

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(128 * 1024)

	connCtx, cancelConn := context.WithCancel(s.wsCtx)
	defer cancelConn()
	stopReq := context.AfterFunc(r.Context(), func() {
		cancelConn()
		_ = conn.CloseNow()
	})
	defer stopReq()

	// Reader goroutine forwards interactive mouse/wheel/keyboard input & resize to Chromium.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer cancelConn()
		for {
			_, data, rerr := conn.Read(connCtx)
			if rerr != nil {
				return
			}
			var msg browserWSClientMessage
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "input":
				if msg.Event != nil {
					_ = svc.DispatchInput(connCtx, scope, *msg.Event)
				}
			case "resize":
				if msg.Width > 0 && msg.Height > 0 {
					_, _ = svc.Resize(connCtx, scope, msg.Width, msg.Height)
				}
			}
		}
	}()

	for {
		select {
		case <-connCtx.Done():
			<-readDone
			return
		case frame, ok := <-framesCh:
			if !ok {
				wCtx, cancel := context.WithTimeout(context.Background(), s.writeTimeout)
				_ = wsjson.Write(wCtx, conn, browserWSServerFrame{
					Type:  "closed",
					TabID: scope.TabID,
				})
				cancel()
				_ = conn.Close(websocket.StatusNormalClosure, "tab_closed")
				cancelConn()
				<-readDone
				return
			}
			wCtx, cancel := context.WithTimeout(connCtx, s.writeTimeout)
			err := wsjson.Write(wCtx, conn, browserWSServerFrame{
				Type:     "frame",
				TabID:    frame.TabID,
				Seq:      frame.Seq,
				MimeType: frame.MimeType,
				Data:     frame.Data,
				Width:    frame.Width,
				Height:   frame.Height,
			})
			cancel()
			if err != nil {
				cancelConn()
				<-readDone
				return
			}
		}
	}
}

func humanTabScope(r *http.Request) appbrowser.TabActionScope {
	return appbrowser.TabActionScope{
		TabID: domain.TabID(r.PathValue("tabId")),
		Actor: domain.ActorHuman,
	}
}

func writeBrowserError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrTabNotFound):
		writeError(w, http.StatusNotFound, "tab_not_found", err.Error())
	case errors.Is(err, domain.ErrTabClosed):
		writeError(w, http.StatusConflict, "tab_closed", err.Error())
	case errors.Is(err, domain.ErrTabLimitReached):
		writeError(w, http.StatusTooManyRequests, "tab_limit_reached", err.Error())
	case errors.Is(err, domain.ErrInvalidURL):
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
	case errors.Is(err, domain.ErrPermissionDenied):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, domain.ErrBrowserNotFound):
		writeError(w, http.StatusServiceUnavailable, "browser_not_found", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "browser_error", err.Error())
	}
}

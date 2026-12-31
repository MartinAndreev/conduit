package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	appbrowser "github.com/MartinAndreev/conduit/internal/app/browser"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	mcptools "github.com/MartinAndreev/conduit/internal/app/mcp/tools"
	domain "github.com/MartinAndreev/conduit/internal/browser"
	"github.com/MartinAndreev/conduit/internal/browserinfra"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/process"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestBrowserMultiTabCDPScreencastMCPAndBoundedCleanup(t *testing.T) {
	if _, err := browserinfra.DiscoverChromium(); err != nil {
		t.Skipf("chromium not installed in test environment: %v", err)
	}

	// Local dev server that explicitly sets X-Frame-Options: DENY & CSP frame-ancestors 'none'
	// plus emits a console secret and authenticated fetch request to prove redaction.
	devServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		switch r.URL.Path {
		case "/api/ping":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Set-Cookie", "sid=super-secret-cookie; HttpOnly")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/page2":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Page Two</title></head><body><h1>Page Two</h1></body></html>`))
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Conduit Dev App</title></head><body>
				<h1 id="heading">Hello Conduit</h1>
				<input id="name-input" type="text" value="" />
				<button id="go-btn" onclick="
					document.getElementById('heading').textContent = 'Clicked:' + document.getElementById('name-input').value;
					console.error('leak sk-ant-api03-abcdefghijklmnopqrstuvwxyz1234567890');
					fetch('/api/ping?access_token=topsecret', { headers: { Authorization: 'Bearer super-secret-jwt' } });
				">Click Me</button>
			</body></html>`))
		}
	}))
	defer devServer.Close()

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-browser-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	browserSvc := appbrowser.NewService(appbrowser.Config{
		DataDir: paths.DataDir,
	})

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:  testDataDirLocker{paths: paths},
		Browser: browserSvc,
	})
	if err != nil {
		t.Fatalf("new daemon service: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(context.Background(), srv)
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	defer func() {
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			t.Errorf("daemon shutdown incomplete: %+v", report)
		}
	}()

	authHeader := "Bearer " + info.AuthToken

	doJSON := func(method, path string, body any) (*http.Response, map[string]any) {
		t.Helper()
		var reader *strings.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = strings.NewReader(string(b))
		} else {
			reader = strings.NewReader("")
		}
		req, err := http.NewRequest(method, info.HTTPURL+path, reader)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("Authorization", authHeader)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		var decoded map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&decoded)
		resp.Body.Close()
		return resp, decoded
	}

	// 1. Open Tab 1 on X-Frame-Options: DENY local dev server
	resp, data := doJSON(http.MethodPost, "/api/v1/projects/proj_1/browser/tabs", map[string]any{
		"url":    devServer.URL,
		"width":  1024,
		"height": 640,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create tab 1 status=%d body=%+v", resp.StatusCode, data)
	}
	tab1 := data["tab"].(map[string]any)
	tab1ID := tab1["id"].(string)

	// 2. Open Tab 2 on /page2 to prove multi-tab support
	resp2, data2 := doJSON(http.MethodPost, "/api/v1/projects/proj_1/browser/tabs", map[string]any{
		"url": devServer.URL + "/page2",
	})
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("create tab 2 status=%d body=%+v", resp2.StatusCode, data2)
	}
	tab2ID := data2["tab"].(map[string]any)["id"].(string)

	// List tabs should return 2 tabs
	respList, listData := doJSON(http.MethodGet, "/api/v1/projects/proj_1/browser/tabs", nil)
	if respList.StatusCode != http.StatusOK {
		t.Fatalf("list tabs status=%d", respList.StatusCode)
	}
	if tabs := listData["tabs"].([]any); len(tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(tabs))
	}

	// 3. Connect live screencast WebSocket and verify JPEG frame arrives
	_, ticketData := doJSON(http.MethodPost, "/api/v1/ws-tickets", nil)
	ticket := ticketData["ticket"].(string)
	wsURL := strings.Replace(info.HTTPURL, "http://", "ws://", 1) + "/api/v1/browser/tabs/" + tab1ID + "/ws?ticket=" + ticket
	wsCtx, wsCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer wsCancel()
	wsConn, wsResp, err := websocket.Dial(wsCtx, wsURL, nil)
	if err != nil {
		var respBody string
		if wsResp != nil && wsResp.Body != nil {
			b, _ := io.ReadAll(wsResp.Body)
			_ = wsResp.Body.Close()
			respBody = string(b)
		}
		t.Fatalf("dial browser ws: %v body=%s", err, respBody)
	}
	wsConn.SetReadLimit(16 * 1024 * 1024)
	var frame struct {
		Type string `json:"type"`
		Data string `json:"data"`
	}
	if err := wsjson.Read(wsCtx, wsConn, &frame); err != nil {
		t.Fatalf("read initial screencast frame: %v", err)
	}
	if frame.Type != "frame" || frame.Data == "" {
		t.Fatalf("unexpected ws frame: type=%q dataLen=%d", frame.Type, len(frame.Data))
	}
	_ = wsConn.Close(websocket.StatusNormalClosure, "done")

	// 4. Exercise Conduit MCP browser tools (type, click, logs with redaction, screenshot)
	reg := mcptools.NewRegistry(mcptools.Ports{Browser: browserSvc})
	lease := domainmcp.SessionLease{
		ID: "lease_browser_test",
		SessionIdentity: domainmcp.SessionIdentity{
			BotID:     "tester",
			Role:      domainmcp.RoleTester,
			ScopeKind: domainmcp.ScopeProjectThread,
			ProjectID: "proj_1",
			ThreadID:  "thr_1",
		},
		AllowedCapabilities: []domainmcp.Capability{domainmcp.CapBrowserRead, domainmcp.CapBrowserControl},
	}

	// Poll until DOM elements are mounted and ready (avoids flake under heavy parallel -race CPU load).
	domReadyDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(domReadyDeadline) {
		evalCtx, evalCancel := context.WithTimeout(context.Background(), 3*time.Second)
		ready, _, evalErr := browserSvc.Evaluate(evalCtx, appbrowser.TabActionScope{
			TabID: domain.TabID(tab1ID),
			Actor: domain.ActorHuman,
		}, `Boolean(document.getElementById('name-input') && document.getElementById('go-btn'))`)
		evalCancel()
		if evalErr == nil && strings.Contains(ready, "true") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	callMCP := func(name domainmcp.ToolName, args any) map[string]any {
		t.Helper()
		entry, ok := reg.Lookup(name)
		if !ok {
			t.Fatalf("mcp tool %s not registered", name)
		}
		raw, _ := json.Marshal(args)
		callCtx, callCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer callCancel()
		res, err := entry.Execute(callCtx, mcptools.Ports{Browser: browserSvc}, lease, raw)
		if err != nil {
			t.Fatalf("mcp %s failed: %v", name, err)
		}
		b, _ := json.Marshal(res)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}

	callMCP(domainmcp.ToolBrowserType, map[string]any{
		"tab_id":   tab1ID,
		"selector": "#name-input",
		"text":     "MCPWorks",
	})
	callMCP(domainmcp.ToolBrowserClick, map[string]any{
		"tab_id":   tab1ID,
		"selector": "#go-btn",
	})

	// Poll briefly for click handler DOM update + fetch + console event.
	var evalVal string
	clickDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(clickDeadline) {
		evalCtx, evalCancel := context.WithTimeout(context.Background(), 3*time.Second)
		v, _, evalErr := browserSvc.Evaluate(evalCtx, appbrowser.TabActionScope{
			TabID: domain.TabID(tab1ID),
			Actor: domain.ActorHuman,
		}, `document.getElementById('heading').textContent`)
		evalCancel()
		if evalErr == nil {
			evalVal = v
			if strings.Contains(evalVal, "Clicked:MCPWorks") {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	if !strings.Contains(evalVal, "Clicked:MCPWorks") {
		t.Fatalf("expected heading to contain Clicked:MCPWorks, got %s", evalVal)
	}
	// Allow async fetch response + console redaction log event to land.
	time.Sleep(250 * time.Millisecond)

	// Verify redacted console & network logs via MCP tool (with include_headers=true to inspect header redaction)
	logsOut := callMCP(domainmcp.ToolBrowserLogs, map[string]any{"tab_id": tab1ID, "limit": 50, "include_headers": true})
	logsJSON, _ := json.Marshal(logsOut)
	logsStr := string(logsJSON)
	if strings.Contains(logsStr, "super-secret-jwt") ||
		strings.Contains(logsStr, "super-secret-cookie") ||
		strings.Contains(logsStr, "topsecret") ||
		strings.Contains(logsStr, "sk-ant-api03-abcdefghijklmnopqrstuvwxyz1234567890") {
		t.Fatalf("redaction leaked sensitive secret in browser logs: %s", logsStr)
	}
	if !strings.Contains(logsStr, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] markers in browser logs: %s", logsStr)
	}

	// Verify MCP screenshot returns native MCP image content + compact metadata (no raw base64 in metadata)
	shotOut := callMCP(domainmcp.ToolBrowserScreenshot, map[string]any{"tab_id": tab1ID})
	contentItems, _ := shotOut["Content"].([]any)
	if len(contentItems) != 1 {
		t.Fatalf("expected 1 native MCP image content item, got %+v", shotOut)
	}
	imgItem, _ := contentItems[0].(map[string]any)
	if imgItem["type"] != "image" || imgItem["mimeType"] != "image/jpeg" {
		t.Fatalf("expected type=image mimeType=image/jpeg, got %+v", imgItem)
	}
	shotB64, _ := imgItem["data"].(string)
	if len(shotB64) < 100 {
		t.Fatalf("expected non-empty base64 screenshot, got len=%d", len(shotB64))
	}

	// Verify MCP snapshot returns visible text, refs, and unique selectors, and
	// that refs advance monotonically so clicking a stale ref fails with stale_ref.
	snapOut := callMCP(domainmcp.ToolBrowserSnapshot, map[string]any{"tab_id": tab1ID})
	if txt, _ := snapOut["text"].(string); !strings.Contains(txt, "Clicked:MCPWorks") {
		t.Fatalf("expected snapshot text to contain Clicked:MCPWorks, got %+v", snapOut)
	}
	elems1, _ := snapOut["elements"].([]any)
	if len(elems1) == 0 {
		t.Fatalf("expected interactive elements in snapshot #1, got %+v", snapOut)
	}
	firstRef, _ := elems1[0].(map[string]any)["ref"].(string)
	snapOut2 := callMCP(domainmcp.ToolBrowserSnapshot, map[string]any{"tab_id": tab1ID})
	elems2, _ := snapOut2["elements"].([]any)
	if len(elems2) == 0 {
		t.Fatalf("expected interactive elements in snapshot #2, got %+v", snapOut2)
	}
	secondRef, _ := elems2[0].(map[string]any)["ref"].(string)
	if firstRef == "" || secondRef == "" || firstRef == secondRef {
		t.Fatalf("expected monotonic ref numbers across snapshots, got #1=%q #2=%q", firstRef, secondRef)
	}
	clickEntry, _ := reg.Lookup(domainmcp.ToolBrowserClick)
	staleArgs, _ := json.Marshal(map[string]any{"tab_id": tab1ID, "ref": firstRef})
	if _, staleErr := clickEntry.Execute(context.Background(), mcptools.Ports{Browser: browserSvc}, lease, staleArgs); staleErr == nil || !strings.Contains(staleErr.Error(), "stale_ref") {
		t.Fatalf("expected stale_ref error clicking old ref %q after second snapshot, got %v", firstRef, staleErr)
	}

	// 4b. Exercise CON-14 DOM Element Picker inspect-element endpoint
	respInsp, inspData := doJSON(http.MethodGet, "/api/v1/browser/tabs/"+tab1ID+"/inspect-element?x=30&y=25", nil)
	if respInsp.StatusCode != http.StatusOK {
		t.Fatalf("inspect-element status=%d body=%+v", respInsp.StatusCode, inspData)
	}
	if sel, _ := inspData["selector"].(string); sel == "" {
		t.Fatalf("expected non-empty selector from inspect-element, got %+v", inspData)
	}
	if _, ok := inspData["computed_styles"].(map[string]any); !ok {
		t.Fatalf("expected computed_styles map in inspect-element, got %+v", inspData)
	}

	// 5. Close both tabs and verify bounded Chromium process cleanup (0 instances, 0 unfinalized procs)
	callMCP(domainmcp.ToolBrowserClose, map[string]any{"tab_id": tab2ID})
	respDel, _ := doJSON(http.MethodDelete, "/api/v1/browser/tabs/"+tab1ID, nil)
	if respDel.StatusCode != http.StatusOK {
		t.Fatalf("close tab 1 status=%d", respDel.StatusCode)
	}
	if n := browserSvc.ActiveInstanceCount(); n != 0 {
		t.Fatalf("expected 0 active chromium instances after closing all tabs, got %d", n)
	}
	if unfin := process.UnfinalizedProcesses(); unfin != 0 {
		t.Fatalf("expected 0 unfinalized processes after bounded chromium cleanup, got %d", unfin)
	}
}

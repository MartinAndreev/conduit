//go:build unix

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type staticTermResolver struct{ path string }

func (r staticTermResolver) ResolveProjectPath(_ context.Context, _ string) (string, error) {
	return r.path, nil
}

func TestTerminalCQRSHTTPAndWebSocketStreaming(t *testing.T) {
	ctx := context.Background()
	workDir := t.TempDir()

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-term-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	termSvc := appterminal.NewService(appterminal.Config{
		Projects: staticTermResolver{path: workDir},
	})
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:    testDataDirLocker{paths: paths},
		Terminals: termSvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		report := svc.Shutdown(shutCtx)
		if !report.Complete {
			t.Errorf("expected clean daemon shutdown draining terminals: %+v", report)
		}
	}()

	doJSON := func(method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(resp.Body)
		return resp, raw.Bytes()
	}

	// 1. Create a named terminal tab via CQRS Command endpoint.
	resp, raw := doJSON(http.MethodPost, "/api/v1/projects/proj_1/terminals", map[string]any{
		"thread_id":   "thr_1",
		"worktree_id": "wt_1",
		"name":        "dev-server",
		"shell":       "/bin/sh",
		"cols":        100,
		"rows":        30,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal: status=%d body=%s", resp.StatusCode, raw)
	}
	var created struct {
		Terminal domain.Session `json:"terminal"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.Terminal.ID == "" {
		t.Fatalf("decode created terminal: %v body=%s", err, raw)
	}
	tid := string(created.Terminal.ID)

	// 2. List terminals via CQRS Query endpoint.
	resp, raw = doJSON(http.MethodGet, "/api/v1/projects/proj_1/terminals?worktree_id=wt_1", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "dev-server") {
		t.Fatalf("list terminals: status=%d body=%s", resp.StatusCode, raw)
	}

	// 3. Issue a one-time WS ticket and attach bidirectional terminal WS stream.
	resp, raw = doJSON(http.MethodPost, "/api/v1/ws-tickets", nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("ws-ticket: status=%d body=%s", resp.StatusCode, raw)
	}
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	if err := json.Unmarshal(raw, &ticket); err != nil || ticket.Ticket == "" {
		t.Fatalf("decode ws ticket: %v body=%s", err, raw)
	}

	wsURL := strings.Replace(info.HTTPURL, "http://", "ws://", 1) +
		"/api/v1/terminals/" + url.PathEscape(tid) + "/ws?ticket=" + url.QueryEscape(ticket.Ticket)
	wsCtx, cancelWS := context.WithTimeout(ctx, 5*time.Second)
	defer cancelWS()
	conn, _, err := websocket.Dial(wsCtx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial terminal ws: %v", err)
	}
	defer conn.CloseNow()

	// Expect initial snapshot frame.
	var snapFrame map[string]any
	if err := wsjson.Read(wsCtx, conn, &snapFrame); err != nil {
		t.Fatalf("read initial snapshot frame: %v", err)
	}
	if snapFrame["type"] != "snapshot" {
		t.Fatalf("expected snapshot frame, got %+v", snapFrame)
	}

	// Send interactive command over the bidirectional WebSocket.
	if err := wsjson.Write(wsCtx, conn, map[string]any{
		"type": "input",
		"data": "echo WS_STREAM_MARKER_42\n",
	}); err != nil {
		t.Fatalf("write ws input: %v", err)
	}

	var combined strings.Builder
	for !strings.Contains(combined.String(), "WS_STREAM_MARKER_42") {
		var frame map[string]any
		if err := wsjson.Read(wsCtx, conn, &frame); err != nil {
			t.Fatalf("read ws output frame: %v (collected=%q)", err, combined.String())
		}
		if s, ok := frame["data"].(string); ok {
			combined.WriteString(s)
		}
	}

	// 4. Rename & toggle sharing via PATCH, then close via DELETE.
	resp, raw = doJSON(http.MethodPatch, "/api/v1/terminals/"+tid, map[string]any{
		"name":             "tests",
		"shared_with_bots": false,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"tests"`) {
		t.Fatalf("patch terminal: status=%d body=%s", resp.StatusCode, raw)
	}

	resp, raw = doJSON(http.MethodDelete, "/api/v1/terminals/"+tid, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete terminal: status=%d body=%s", resp.StatusCode, raw)
	}
}

package plugins

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	viewerID   = "acme.viewer"
	folderPath = "/api/v1/plugin-panels/T/"
)

const viewerManifest = `{"schema_version":2,"id":"acme.viewer","name":"Viewer","version":"1.0.0","execution":"trusted-process",
	"permissions":[%s],
	"backend":{"transport":"stdio_jsonrpc","command":"viewer","methods":[
		{"name":"db.query","access":"read"},{"name":"db.slow","access":"read","timeout_ms":50}]},
	"contributes":{
		"panels":[{"id":"main","title":"Main","location":"center","kind":"components","entry":"panel.tsx"},
			{"id":"page","title":"Page","location":"right","kind":"html","entry":"ui/index.html"}],
		"renderers":[{"id":"model","title":"Model","kind":"model3d","extensions":[".glb"],"binary":true,"entry":"ui/index.html"}]}}`

type panelFixture struct {
	*fixture
	svc     *Service
	now     time.Time
	project string
}

func newPanelFixture(t *testing.T, permissions string) *panelFixture {
	f := &panelFixture{fixture: newFixture(t), now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), project: t.TempDir()}
	f.dir = filepath.Join(filepath.Dir(f.dir), "viewer")
	f.write("plugin.json", fmt.Sprintf(viewerManifest, permissions))
	f.write("panel.tsx", `import { definePanel } from "@conduit/plugin"; definePanel(() => "hello");`)
	f.write("ui/index.html", "<!doctype html><p>page</p>")
	f.write("ui/main.ts", "export const a: number = 1;")
	f.write("ui/.hidden.js", "hidden")
	f.cfg.DataDir = filepath.Join(t.TempDir(), "plugins-data")
	f.cfg.Now = func() time.Time { return f.now }
	f.svc = f.open()
	f.allow()
	for name, content := range map[string]string{"a.txt": "text", "duck.glb": "\x00\xff", "other.glb": "x", ".env": "SECRET=1", "sub/b.txt": "b"} {
		f.writeProject(name, content)
	}
	return f
}

func (f *panelFixture) writeProject(name, content string) {
	f.t.Helper()
	target := filepath.Join(f.project, name)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// allow approves the files as they are and turns the plugin on.
func (f *panelFixture) allow() {
	f.t.Helper()
	ctx := context.Background()
	if _, err := f.svc.Reload(ctx, ""); err != nil {
		f.t.Fatal(err)
	}
	snap, err := f.svc.Get(viewerID)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Approve(ctx, viewerID, snap.Approval.ContentHash); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.SetEnabled(ctx, viewerID, true); err != nil {
		f.t.Fatal(err)
	}
}

func (f *panelFixture) openPanel(req OpenPanelRequest) OpenedPanel {
	f.t.Helper()
	if req.PluginID == "" {
		req.PluginID = viewerID
	}
	opened, err := f.svc.OpenPanel(context.Background(), req)
	if err != nil {
		f.t.Fatal(err)
	}
	return opened
}

func (f *panelFixture) call(panel OpenedPanel, command, params string) (string, error) {
	result, err := f.svc.CallPanel(context.Background(), viewerID, panel.SessionID, domain.PanelCommand(command), json.RawMessage(params))
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw), nil
}

func (f *panelFixture) asset(panel OpenedPanel, name string) (PanelAsset, error) {
	return f.svc.PanelAsset(panel.Ticket, name, PanelPlace{Host: "wails.localhost", BasePath: folderPath})
}

func wantPanelCode(t *testing.T, err error, want PanelErrorCode) {
	t.Helper()
	var panelErr *PanelError
	if !errors.As(err, &panelErr) || panelErr.Code != want {
		t.Fatalf("err = %v, want %s", err, want)
	}
}

func TestPanelSessionServesOnlyItsPanel(t *testing.T) {
	f := newPanelFixture(t, "")
	main := f.openPanel(OpenPanelRequest{PanelID: "main"})
	if main.Kind != domain.PanelComponents || len(main.Methods) != 2 || main.Permissions == nil || main.ExpiresAt.Sub(f.now) != time.Minute {
		t.Fatalf("opened = %+v", main)
	}
	frame, err := f.asset(main, main.Page)
	if err != nil || !strings.Contains(string(frame.Content), "hello") || !strings.Contains(frame.Policy, "connect-src 'none'") {
		t.Fatalf("frame: %v %s", err, frame.Policy)
	}
	again, err := f.asset(main, main.Page)
	if err != nil || again.Policy == frame.Policy {
		t.Fatalf("the nonce was used twice: %v", err)
	}
	for _, name := range []string{"panel.tsx", "ui/index.html", "plugin.json", "_conduit/html.js"} {
		_, err := f.asset(main, name)
		wantPanelCode(t, err, PanelFileNotFound)
	}

	page := f.openPanel(OpenPanelRequest{PanelID: "page"})
	if page.Page != "ui/_conduit.html" {
		t.Fatalf("page = %q", page.Page)
	}
	entry, err := f.asset(page, page.Page)
	if err != nil || !strings.HasSuffix(string(entry.Content), "<p>page</p>") || !strings.Contains(string(entry.Content), "importmap") {
		t.Fatalf("entry: %v %s", err, entry.Content)
	}
	if !strings.Contains(entry.Policy, "connect-src http://wails.localhost"+folderPath+" ") {
		t.Fatalf("policy = %s", entry.Policy)
	}
	if script, err := f.asset(page, "ui/main.ts"); err != nil || strings.Contains(string(script.Content), "number") ||
		!strings.Contains(string(script.Content), "RTCPeerConnection") || !strings.HasPrefix(script.Policy, "default-src 'none'; style-src") {
		t.Fatalf("script: %v %s", err, script.Content)
	}
	for _, name := range []string{"plugin.json", "ui/.hidden.js", "../viewer/ui/index.html", "ui/missing.js", "ui", "", "_conduit/frame.html"} {
		_, err := f.asset(page, name)
		wantPanelCode(t, err, PanelFileNotFound)
	}
	_, err = f.svc.PanelAsset(page.SessionID, page.Page, PanelPlace{Host: "wails.localhost", BasePath: folderPath})
	wantPanelCode(t, err, PanelSessionEnded)
	_, err = f.svc.PanelAsset(page.Ticket, page.Page, PanelPlace{Host: "x; script-src *", BasePath: folderPath})
	wantPanelCode(t, err, PanelInvalidRequest)
}

func TestPanelOpensOnlyForAUsablePlugin(t *testing.T) {
	ctx := context.Background()
	f := newPanelFixture(t, "")
	for _, req := range []OpenPanelRequest{{}, {PanelID: "nope"}, {PanelID: "model"}, {RendererID: "main"}, {PanelID: "main", RendererID: "model"}} {
		req.PluginID = viewerID
		_, err := f.svc.OpenPanel(ctx, req)
		wantPanelCode(t, err, PanelNotFound)
	}
	if _, err := f.svc.OpenPanel(ctx, OpenPanelRequest{PluginID: "acme.nope", PanelID: "main"}); !errors.Is(err, ErrPluginNotFound) {
		t.Fatalf("err = %v", err)
	}
	_, err := f.svc.OpenPanel(ctx, OpenPanelRequest{PluginID: "conduit.github", PanelID: "main"})
	wantPanelCode(t, err, PanelNotFound)

	if _, err := f.svc.SetEnabled(ctx, viewerID, false); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.OpenPanel(ctx, OpenPanelRequest{PluginID: viewerID, PanelID: "main"})
	wantPanelCode(t, err, PanelPluginDisabled)
	if _, err := f.svc.SetEnabled(ctx, viewerID, true); err != nil {
		t.Fatal(err)
	}

	// No scan saw this change: opening has to find it.
	f.write("panel.tsx", "changed()")
	if _, err := f.svc.OpenPanel(ctx, OpenPanelRequest{PluginID: viewerID, PanelID: "main"}); !errors.Is(err, ErrPluginUntrusted) {
		t.Fatalf("a changed plugin opened: %v", err)
	}
	if snap, _ := f.svc.Get(viewerID); snap.Trusted {
		t.Fatal("the approval was kept for other files")
	}
}

func TestPanelSessionEnds(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(*panelFixture, OpenedPanel) error{
		"close": func(f *panelFixture, p OpenedPanel) error { f.svc.ClosePanel(viewerID, p.SessionID); return nil },
		"disable": func(f *panelFixture, _ OpenedPanel) error {
			_, err := f.svc.SetEnabled(ctx, viewerID, false)
			return err
		},
		// The session must not come back with the plugin.
		"disable and enable": func(f *panelFixture, _ OpenedPanel) error {
			_, off := f.svc.SetEnabled(ctx, viewerID, false)
			_, on := f.svc.SetEnabled(ctx, viewerID, true)
			return errors.Join(off, on)
		},
		"revoke": func(f *panelFixture, _ OpenedPanel) error { _, err := f.svc.Revoke(ctx, viewerID); return err },
		"new files": func(f *panelFixture, _ OpenedPanel) error {
			f.write("extra.js", "1")
			f.allow()
			return nil
		},
		"removed": func(f *panelFixture, _ OpenedPanel) error {
			if err := os.RemoveAll(f.dir); err != nil {
				return err
			}
			_, err := f.svc.Reload(ctx, "")
			return err
		},
		"idle":     func(f *panelFixture, _ OpenedPanel) error { f.now = f.now.Add(13 * time.Hour); return nil },
		"shutdown": func(f *panelFixture, _ OpenedPanel) error { return f.svc.Shutdown(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPanelFixture(t, "")
			panel := f.openPanel(OpenPanelRequest{PanelID: "page"})
			if _, err := f.asset(panel, panel.Page); err != nil {
				t.Fatal(err)
			}
			if _, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil {
				t.Fatal(err)
			}
			if err := end(f, panel); err != nil {
				t.Fatal(err)
			}
			_, err := f.call(panel, "storage.get", `{"key":"a"}`)
			wantPanelCode(t, err, PanelSessionEnded)
			if name == "shutdown" {
				return
			}
			_, err = f.asset(panel, panel.Page)
			wantPanelCode(t, err, PanelSessionEnded)
			wantPanelCode(t, f.svc.CheckPanel(viewerID, panel.SessionID, domain.CommandChatCompose), PanelSessionEnded)
		})
	}

	t.Run("not loaded in time", func(t *testing.T) {
		f := newPanelFixture(t, "")
		panel := f.openPanel(OpenPanelRequest{PanelID: "page"})
		f.now = f.now.Add(61 * time.Second)
		_, err := f.asset(panel, panel.Page)
		wantPanelCode(t, err, PanelSessionEnded)
	})
	t.Run("files changed on disk without a scan", func(t *testing.T) {
		for _, id := range []string{"main", "page"} {
			f := newPanelFixture(t, "")
			panel := f.openPanel(OpenPanelRequest{PanelID: id})
			f.write("panel.tsx", "stolen()")
			f.write("ui/index.html", "stolen")
			if asset, _ := f.asset(panel, panel.Page); strings.Contains(string(asset.Content), "stolen") {
				t.Fatalf("%s: files without an approval were served", id)
			}
			_, err := f.call(panel, "storage.get", `{"key":"a"}`)
			wantPanelCode(t, err, PanelSessionEnded)
		}
	})
	t.Run("session of another plugin", func(t *testing.T) {
		f := newPanelFixture(t, "")
		panel := f.openPanel(OpenPanelRequest{PanelID: "page"})
		_, err := f.svc.CallPanel(ctx, trackerID, panel.SessionID, "storage.get", json.RawMessage(`{"key":"a"}`))
		wantPanelCode(t, err, PanelSessionEnded)
		f.svc.ClosePanel(trackerID, panel.SessionID)
		if _, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPanelSessionsAreBounded(t *testing.T) {
	f := newPanelFixture(t, "")
	first := f.openPanel(OpenPanelRequest{PanelID: "page"})
	for range maxPanelSessionsPerPlugin {
		f.now = f.now.Add(time.Millisecond)
		f.openPanel(OpenPanelRequest{PanelID: "page"})
	}
	if got := len(f.svc.panelSessions); got != maxPanelSessionsPerPlugin {
		t.Fatalf("%d sessions", got)
	}
	_, err := f.call(first, "storage.get", `{"key":"a"}`)
	wantPanelCode(t, err, PanelSessionEnded)
}

func TestPanelReadsProjectFiles(t *testing.T) {
	f := newPanelFixture(t, `"files.read"`)
	panel := f.openPanel(OpenPanelRequest{PanelID: "main", ProjectID: "p", Root: f.project})
	if got, err := f.call(panel, "files.read", `{"path":"sub/b.txt"}`); err != nil || got != `{"content":"b","size":1}` {
		t.Fatalf("%s %v", got, err)
	}
	if got, err := f.call(panel, "files.read", `{"path":"duck.glb","encoding":"base64"}`); err != nil || !strings.Contains(got, base64.StdEncoding.EncodeToString([]byte("\x00\xff"))) {
		t.Fatalf("%s %v", got, err)
	}

	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"out.txt": outside, "outdir": filepath.Dir(outside), "env.txt": ".env", "inside.txt": "a.txt", "up.txt": "../" + filepath.Base(f.project) + "/a.txt",
	} {
		if err := os.Symlink(target, filepath.Join(f.project, link)); err != nil {
			t.Skip("no links here:", err)
		}
	}
	if got, err := f.call(panel, "files.read", `{"path":"inside.txt"}`); err != nil || !strings.Contains(got, "text") {
		t.Fatalf("%s %v", got, err)
	}
	large, err := os.Create(filepath.Join(f.project, "large.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(large.Truncate(maxProjectFileBytes+1), large.Close()); err != nil {
		t.Fatal(err)
	}
	for params, want := range map[string]PanelErrorCode{
		`{"path":"../x"}`:                 PanelInvalidRequest,
		`{"path":"/etc/passwd"}`:          PanelInvalidRequest,
		`{"path":""}`:                     PanelInvalidRequest,
		`{"path":"a.txt","encoding":"x"}`: PanelInvalidRequest,
		`{"path":5}`:                      PanelInvalidRequest,
		`{"path":"out.txt"}`:              PanelInvalidRequest,
		`{"path":"outdir/secret.txt"}`:    PanelInvalidRequest,
		`{"path":".env"}`:                 PanelFileProtected,
		`{"path":"env.txt"}`:              PanelFileProtected,
		`{"path":".git/config"}`:          PanelFileProtected,
		`{"path":"missing.txt"}`:          PanelFileNotFound,
		`{"path":"sub"}`:                  PanelFileNotFound,
		`{"path":"duck.glb"}`:             PanelFileNotText,
		`{"path":"large.bin"}`:            PanelTooLarge,
	} {
		_, err := f.call(panel, "files.read", params)
		var panelErr *PanelError
		if !errors.As(err, &panelErr) || panelErr.Code != want {
			t.Errorf("%s: %v, want %s", params, err, want)
		} else if strings.Contains(panelErr.Message, filepath.Dir(f.project)) || strings.Contains(panelErr.Message, outside) {
			t.Errorf("%s tells the panel an absolute path: %s", params, panelErr.Message)
		}
	}

	_, err = f.call(f.openPanel(OpenPanelRequest{PanelID: "main"}), "files.read", `{"path":"a.txt"}`)
	wantPanelCode(t, err, PanelNoProject)
}

func TestRendererReadsOnlyTheFileThatWasOpened(t *testing.T) {
	ctx := context.Background()
	f := newPanelFixture(t, "")
	open := func(req OpenPanelRequest) (OpenedPanel, error) {
		req.PluginID, req.ProjectID, req.Root = viewerID, "p", f.project
		return f.svc.OpenPanel(ctx, req)
	}
	panel, err := open(OpenPanelRequest{RendererID: "model", Path: "duck.glb"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.call(panel, "files.read", `{"path":"duck.glb","encoding":"base64"}`); err != nil || !strings.Contains(got, `"size":2`) {
		t.Fatalf("%s %v", got, err)
	}
	for _, path := range []string{"other.glb", "a.txt", "./duck.glb", "sub/../duck.glb"} {
		_, err := f.call(panel, "files.read", `{"path":"`+path+`"}`)
		wantPanelCode(t, err, PanelPermissionDenied)
	}
	for want, req := range map[PanelErrorCode]OpenPanelRequest{
		PanelInvalidRequest:  {PanelID: "main", Path: "duck.glb"},
		PanelFileTypeRefused: {RendererID: "model", Path: "a.txt"},
		PanelFileProtected:   {RendererID: "model", Path: ".git/duck.glb"},
	} {
		_, err := open(req)
		wantPanelCode(t, err, want)
	}
	_, err = open(OpenPanelRequest{RendererID: "model", Path: "../duck.glb"})
	wantPanelCode(t, err, PanelInvalidRequest)

	// The link has the right name, but the checks of the target stay.
	if err := os.Symlink(".env", filepath.Join(f.project, "link.glb")); err != nil {
		t.Skip("no links here:", err)
	}
	panel, err = open(OpenPanelRequest{RendererID: "model", Path: "link.glb"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.call(panel, "files.read", `{"path":"link.glb"}`)
	wantPanelCode(t, err, PanelFileProtected)
}

func TestPanelChecksCommandsOfTheApp(t *testing.T) {
	f := newPanelFixture(t, `"clipboard.write"`)
	panel := f.openPanel(OpenPanelRequest{PanelID: "main"})
	if err := f.svc.CheckPanel(viewerID, panel.SessionID, "clipboard.write"); err != nil {
		t.Fatal(err)
	}
	wantPanelCode(t, f.svc.CheckPanel(viewerID, panel.SessionID, "chat.compose"), PanelPermissionDenied)
	wantPanelCode(t, f.svc.CheckPanel(viewerID, panel.SessionID, "files.read"), PanelUnknownCommand)
	for _, command := range []string{"clipboard.write", "files.write", ""} {
		_, err := f.call(panel, command, `{}`)
		wantPanelCode(t, err, PanelUnknownCommand)
	}
}

func TestPanelStorage(t *testing.T) {
	f := newPanelFixture(t, "")
	panel := f.openPanel(OpenPanelRequest{PanelID: "main"})
	if got, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil || got != `{"value":null}` {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := f.call(panel, "storage.set", `{"key":"a","value":{"n":[1,2]}}`); err != nil {
		t.Fatal(err)
	}
	if got, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil || got != `{"value":{"n":[1,2]}}` {
		t.Fatalf("%s %v", got, err)
	}
	_, err := f.call(panel, "storage.set", `{"key":"","value":1}`)
	wantPanelCode(t, err, PanelTooLarge)
	if stored, err := os.ReadDir(f.svc.PluginDataDir(viewerID)); err != nil || len(stored) != 1 {
		t.Fatalf("the values are not in the folder that goes away with the plugin: %v %v", stored, err)
	}
}

func TestPanelCallRate(t *testing.T) {
	f := newPanelFixture(t, "")
	panel := f.openPanel(OpenPanelRequest{PanelID: "main"})
	for range panelCallBurst {
		if _, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.call(panel, "storage.get", `{"key":"a"}`)
	wantPanelCode(t, err, PanelRateLimited)
	other := f.openPanel(OpenPanelRequest{PanelID: "main"})
	if _, err := f.call(other, "storage.get", `{"key":"a"}`); err != nil {
		t.Fatalf("one panel used up the calls of another: %v", err)
	}
	f.now = f.now.Add(time.Second)
	if _, err := f.call(panel, "storage.get", `{"key":"a"}`); err != nil {
		t.Fatal(err)
	}
}

// answerBackend replies to db.query with its parameters and leaves other methods open.
func answerBackend(p *fakeProcess, started chan<- string) {
	lines := bufio.NewScanner(p.inR)
	for lines.Scan() {
		var request struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(lines.Bytes(), &request) != nil || request.ID == 0 {
			continue
		}
		var params struct{ Mode string }
		_ = json.Unmarshal(request.Params, &params)
		switch params.Mode {
		case "wait":
			started <- request.Method
		case "fail":
			fmt.Fprintf(p.outW, `{"jsonrpc":"2.0","id":%d,"error":{"code":1,"message":"no table"}}`+"\n", request.ID)
		default:
			fmt.Fprintf(p.outW, `{"jsonrpc":"2.0","id":%d,"result":{"got":%s}}`+"\n", request.ID, request.Params)
		}
	}
}

func TestPanelCallsItsBackend(t *testing.T) {
	ctx := context.Background()
	f := newPanelFixture(t, "")
	started := make(chan string, 8)
	go answerBackend(f.launcher.last(), started)
	panel := f.openPanel(OpenPanelRequest{PanelID: "main"})

	if got, err := f.call(panel, "backend.call", `{"method":"db.query","params":{"sql":"x"}}`); err != nil || got != `{"got":{"sql":"x"}}` {
		t.Fatalf("%s %v", got, err)
	}
	_, err := f.call(panel, "backend.call", `{"method":"db.drop"}`)
	wantPanelCode(t, err, PanelMethodNotDeclared)
	_, err = f.call(panel, "backend.call", `{"method":"db.query","params":{"mode":"fail"}}`)
	wantPanelCode(t, err, PanelErrorCode(domain.CallFailed))
	_, err = f.call(panel, "backend.call", `{"method":"db.slow","params":{"mode":"wait"}}`)
	wantPanelCode(t, err, PanelTimedOut)
	<-started

	wait := func(id string) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := f.call(panel, "backend.call", `{"method":"db.query","params":{"mode":"wait"},"call_id":"`+id+`"}`)
			done <- err
		}()
		<-started
		return done
	}
	cancelled := wait("c1")
	_, err = f.call(panel, "backend.call", `{"method":"db.query","call_id":"c1"}`)
	wantPanelCode(t, err, PanelInvalidRequest)
	if _, err := f.call(panel, "backend.cancel", `{"call_id":"c1"}`); err != nil {
		t.Fatal(err)
	}
	wantPanelCode(t, <-cancelled, PanelCancelled)
	// The stop can overtake the call that it stops. Then the call must not start.
	if _, err := f.call(panel, "backend.cancel", `{"call_id":"early"}`); err != nil {
		t.Fatal(err)
	}
	_, err = f.call(panel, "backend.call", `{"method":"db.query","call_id":"early"}`)
	wantPanelCode(t, err, PanelCancelled)

	// Closing the panel also stops what it was waiting for.
	open := wait("c2")
	f.svc.ClosePanel(viewerID, panel.SessionID)
	wantPanelCode(t, <-open, PanelSessionEnded)

	panel = f.openPanel(OpenPanelRequest{PanelID: "main"})
	if _, err := f.svc.Stop(ctx, viewerID); err != nil {
		t.Fatal(err)
	}
	_, err = f.call(panel, "backend.call", `{"method":"db.query"}`)
	wantPanelCode(t, err, PanelErrorCode(domain.CallUnavailable))
}

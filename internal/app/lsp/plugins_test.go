//go:build unix

package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	domain "github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

// TestMiniLanguageServerProcess is the language server of the plugin in
// testdata. It reports each line with "bad", and its folder and environment.
func TestMiniLanguageServerProcess(t *testing.T) {
	if flag.Arg(0) != "serve" {
		t.Skip("runs only as the server of the test plugin")
	}
	dir, _ := os.Getwd()
	in := bufio.NewReader(os.Stdin)
	send := func(message map[string]any) {
		message["jsonrpc"] = "2.0"
		body, _ := json.Marshal(message)
		fmt.Printf("Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	for {
		header, err := textproto.NewReader(in).ReadMIMEHeader()
		if err != nil {
			os.Exit(0)
		}
		size, _ := strconv.Atoi(header.Get("Content-Length"))
		body := make([]byte, size)
		if _, err := io.ReadFull(in, body); err != nil {
			os.Exit(0)
		}
		var request struct {
			ID     *int64 `json:"id"`
			Method string `json:"method"`
			Params struct {
				TextDocument struct {
					URI        string `json:"uri"`
					LanguageID string `json:"languageId"`
					Text       string `json:"text"`
				} `json:"textDocument"`
				ContentChanges []struct {
					Text string `json:"text"`
				} `json:"contentChanges"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &request)
		if request.Method == "initialize" {
			if _, err := os.Stat("hang"); err == nil {
				_ = os.WriteFile(os.Getenv("MINI_STARTED"), []byte(strconv.Itoa(os.Getpid())), 0o600)
				time.Sleep(time.Minute)
			}
		}
		if request.Method == "exit" {
			os.Exit(0)
		}
		if request.ID != nil {
			send(map[string]any{"id": *request.ID, "result": map[string]any{}})
			continue
		}
		text := request.Params.TextDocument.Text
		if len(request.Params.ContentChanges) > 0 {
			text = request.Params.ContentChanges[0].Text
		} else if request.Method != "textDocument/didOpen" {
			continue
		}
		diagnostics := []map[string]any{}
		for i, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "bad") {
				at := map[string]int{"line": i, "character": 0}
				diagnostics = append(diagnostics, map[string]any{
					"range": map[string]any{"start": at, "end": at}, "severity": 1,
					"source":  "mini " + request.Params.TextDocument.LanguageID,
					"message": fmt.Sprintf("dir=%s token=%q", dir, os.Getenv("MINI_TOKEN")),
				})
			}
		}
		send(map[string]any{"method": "textDocument/publishDiagnostics", "params": map[string]any{
			"uri": request.Params.TextDocument.URI, "diagnostics": diagnostics,
		}})
	}
}

const miniID = "acme.mini"

type miniFixture struct {
	t       *testing.T
	dir     string
	plugins *appplugins.Service
	lsp     *Service
}

func newMiniFixture(t *testing.T) *miniFixture {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &miniFixture{t: t, dir: filepath.Join(home, ".conduit", "plugins", "mini")}
	if err := os.CopyFS(f.dir, os.DirFS("testdata/mini-plugin")); err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	f.write("bin/mini-server", program)

	f.lsp = NewService(Config{
		Roots:   queries.WorktreeRootResolver{Projects: staticRootResolver{path: t.TempDir()}},
		HomeDir: func() (string, error) { return home, nil },
	})
	f.plugins = appplugins.NewService(appplugins.Config{
		UserPluginsDir: filepath.Dir(f.dir),
		StatePath:      filepath.Join(home, ".conduit", "plugins-state.json"),
		OnEditorChange: f.lsp.FollowPlugins,
	})
	f.lsp.UsePlugins(f.plugins)
	f.plugins.List()
	t.Cleanup(func() {
		_ = f.lsp.Shutdown(context.Background())
		_ = f.plugins.Shutdown(context.Background())
	})
	return f
}

func (f *miniFixture) write(name string, content []byte) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *miniFixture) allow() {
	f.t.Helper()
	ctx := context.Background()
	snap, err := f.plugins.Get(miniID)
	if err == nil {
		_, err = f.plugins.Approve(ctx, miniID, snap.Approval.ContentHash)
	}
	if err == nil {
		_, err = f.plugins.SetEnabled(ctx, miniID, true)
	}
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *miniFixture) sync(file, content string) domain.SyncResult {
	f.t.Helper()
	result, err := f.lsp.SyncDocument(context.Background(), SyncRequest{
		ProjectID: "p", RelPath: file, Content: content, WaitBudget: 10 * time.Second,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return result
}

func (f *miniFixture) serverPID() int {
	f.t.Helper()
	pids := f.lsp.ActivePIDs()
	if len(pids) != 1 {
		f.t.Fatalf("running servers = %v, want one", pids)
	}
	return pids[0]
}

func (f *miniFixture) wantGone(pid int) {
	f.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			f.t.Fatalf("server %d still runs", pid)
		}
	}
}

func TestPluginAddsALanguageUntilItIsDisabled(t *testing.T) {
	t.Setenv("MINI_TOKEN", "secret")
	ctx := context.Background()
	f := newMiniFixture(t)

	if got := f.sync("a.mini", "bad"); got.Status != domain.ServerNoProfile {
		t.Fatalf("before the approval: %+v", got)
	}
	if _, err := f.plugins.Grammar(miniID, "mini"); !errors.Is(err, appplugins.ErrPluginInactive) {
		t.Fatalf("grammar before the approval: %v", err)
	}

	f.allow()
	want, _ := os.ReadFile("testdata/mini-plugin/syntaxes/mini.tmLanguage.json")
	if grammar, err := f.plugins.Grammar(miniID, "mini"); err != nil || grammar != string(want) {
		t.Fatalf("grammar = %q, %v", grammar, err)
	}
	for _, file := range []string{"a.mini", "dir/Minifile"} {
		got := f.sync(file, "let a\nbad")
		if got.Status != domain.ServerReady || len(got.Diagnostics) != 1 || got.Diagnostics[0].Range.Start.Line != 1 {
			t.Fatalf("%s: %+v", file, got)
		}
		if d := got.Diagnostics[0]; d.Source != "mini mini" || d.Message != fmt.Sprintf(`dir=%s token=""`, f.dir) {
			t.Fatalf("the server runs in the wrong place or sees a secret: %+v", d)
		}
	}

	pid := f.serverPID()
	if _, err := f.plugins.SetEnabled(ctx, miniID, false); err != nil {
		t.Fatal(err)
	}
	f.wantGone(pid)
	if got := f.sync("a.mini", "bad"); got.Status != domain.ServerNoProfile || len(got.Diagnostics) != 0 {
		t.Fatalf("after disabling: %+v", got)
	}
	if _, err := f.plugins.Grammar(miniID, "mini"); !errors.Is(err, appplugins.ErrPluginInactive) {
		t.Fatalf("grammar after disabling: %v", err)
	}
}

func TestServerStopsWhenItsPluginMayNoLongerRun(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(*miniFixture) error{
		"revoked": func(f *miniFixture) error { _, err := f.plugins.Revoke(ctx, miniID); return err },
		"changed": func(f *miniFixture) error {
			f.write("extra.txt", []byte("x"))
			_, err := f.plugins.Reload(ctx, "")
			return err
		},
		"removed": func(f *miniFixture) error {
			_, err := f.plugins.Reload(ctx, "")
			return errors.Join(os.RemoveAll(f.dir), err, func() error { _, err := f.plugins.Reload(ctx, ""); return err }())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMiniFixture(t)
			f.allow()
			f.sync("a.mini", "bad")
			pid := f.serverPID()
			if err := change(f); err != nil {
				t.Fatal(err)
			}
			f.wantGone(pid)
			if got := f.sync("a.mini", "bad"); got.Status != domain.ServerNoProfile {
				t.Fatalf("status = %+v", got)
			}
		})
	}
}

func TestFilesAreCheckedRightBeforeTheServerStarts(t *testing.T) {
	ctx := context.Background()
	f := newMiniFixture(t)
	f.allow()
	f.write("extra.txt", []byte("changed after the approval"))
	if got := f.sync("a.mini", "bad"); got.Status != domain.ServerNoProfile || len(f.lsp.ActivePIDs()) != 0 {
		t.Fatalf("changed files started: %+v", got)
	}
	if snap, _ := f.plugins.Get(miniID); snap.Trusted {
		t.Fatal("the changed plugin is still approved")
	}

	// A development folder may change, so the new files start.
	if err := f.plugins.RecordOrigin(ctx, miniID, plugins.Origin{Kind: plugins.OriginDev, Path: f.dir}, ""); err != nil {
		t.Fatal(err)
	}
	f.allow()
	f.sync("a.mini", "bad")
	old := f.serverPID()
	f.write("extra.txt", []byte("next version"))
	if _, err := f.plugins.Reload(ctx, ""); err != nil {
		t.Fatal(err)
	}
	f.wantGone(old)
	f.write("extra.txt", []byte("changed without a reload"))
	if got := f.sync("a.mini", "bad"); got.Status != domain.ServerReady || len(got.Diagnostics) != 1 {
		t.Fatalf("new files of a development folder: %+v", got)
	}
}

func TestDisablingStopsAServerThatIsStillStarting(t *testing.T) {
	started := filepath.Join(t.TempDir(), "pid")
	t.Setenv("MINI_STARTED", started)
	f := newMiniFixture(t)
	f.write("hang", nil)
	if _, err := f.plugins.Reload(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	f.allow()
	synced := make(chan domain.SyncResult, 1)
	go func() {
		result, _ := f.lsp.SyncDocument(context.Background(), SyncRequest{ProjectID: "p", RelPath: "a.mini"})
		synced <- result
	}()
	pid := 0
	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(10 * time.Millisecond) {
		raw, _ := os.ReadFile(started)
		pid, _ = strconv.Atoi(string(raw))
		if time.Now().After(deadline) {
			t.Fatal("the server did not start")
		}
	}
	if _, err := f.plugins.SetEnabled(context.Background(), miniID, false); err != nil {
		t.Fatal(err)
	}
	f.wantGone(pid)
	if got := <-synced; got.Status != domain.ServerNoProfile {
		t.Fatalf("status = %+v", got)
	}
}

func TestMissingPluginServerSaysHowToInstallIt(t *testing.T) {
	f := newMiniFixture(t)
	raw, _ := os.ReadFile(filepath.Join(f.dir, "plugin.json"))
	f.write("plugin.json", []byte(strings.Replace(string(raw), "bin/mini-server", "conduit-no-such-server", 1)))
	if _, err := f.plugins.Reload(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	f.allow()
	got := f.sync("a.mini", "")
	if got.Status != domain.ServerNotInstalled || got.ServerName != "Mini (conduit-no-such-server)" || got.InstallHint != "brew install mini-server" {
		t.Fatalf("result = %+v", got)
	}
}

func TestPluginProfilesKeepTheirOrder(t *testing.T) {
	server := plugins.LanguageServerSpec{LanguageID: "zig", Command: `tools\zls`, Extensions: []string{".zig"}}
	profiles := pluginProfiles([]plugins.ContributedServer{
		{PluginID: "a.zig", LanguageName: "Zig", Server: server},
		{PluginID: "a.zig", LanguageName: "Zig", Server: server},
		{PluginID: "b.zig", LanguageName: "Zig", Server: server},
	})
	var ids []string
	for _, p := range profiles {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, " ") != "a.zig/zig a.zig/zig/2 b.zig/zig" || profiles[0].Name != "Zig (zls)" {
		t.Fatalf("profiles = %+v", profiles)
	}
}

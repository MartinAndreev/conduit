package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/presentation/gui/views"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
)

const panelNotesID = "test.notes"

// panelWorktrees knows one worktree, wt_1 of the project proj_1.
type panelWorktrees struct {
	projectstate.WorktreeCacheStore
	path string
}

func (w panelWorktrees) GetWorktree(_ context.Context, projectID, id string) (projectstate.WorktreeCache, error) {
	if projectID != "proj_1" || id != "wt_1" {
		return projectstate.WorktreeCache{}, projectstate.ErrNotFound
	}
	return projectstate.WorktreeCache{ID: id, ProjectID: projectID, CanonicalPath: w.path}, nil
}

type panelAPI struct {
	t       *testing.T
	url     string
	token   string
	plugins *appplugins.Service
}

type openedPanel struct {
	SessionID string `json:"session_id"`
	URL       string `json:"url"`
	Kind      string `json:"kind"`
}

// newPanelAPI starts a daemon with the example plugin, with files put over its own.
func newPanelAPI(t *testing.T, files map[string]string) *panelAPI {
	t.Helper()
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-panels-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	pluginsDir := filepath.Join(paths.DataDir, "plugins")
	if err := os.CopyFS(filepath.Join(pluginsDir, "notes"), os.DirFS("../../pluginsinfra/panelbundle/testdata/notes")); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		file := filepath.Join(pluginsDir, "notes", name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	project, worktree := t.TempDir(), t.TempDir()
	for file, content := range map[string]string{
		filepath.Join(project, "a.note"): "project", filepath.Join(worktree, "a.note"): "worktree", filepath.Join(project, "a.txt"): "text",
	} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pluginsSvc := appplugins.NewService(appplugins.Config{
		UserPluginsDir: pluginsDir,
		StatePath:      filepath.Join(paths.DataDir, "plugins-state.json"),
		DataDir:        filepath.Join(paths.DataDir, "plugins-data"),
	})
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:  testDataDirLocker{paths: paths},
		Plugins: pluginsSvc,
		Workbench: appworkspace.NewWorkbench(appworkspace.Config{
			Projects:      staticRepoResolver{"proj_1": project, "proj_2": t.TempDir()},
			FS:            workspaceinfra.FSAdapter{},
			WorktreeCache: panelWorktrees{path: worktree},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := svc.Start(ctx, httpapi.NewServer(svc, httpapi.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Shutdown(context.Background()) })

	if _, err := pluginsSvc.Reload(ctx, ""); err != nil {
		t.Fatal(err)
	}
	snap, err := pluginsSvc.Get(panelNotesID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pluginsSvc.Approve(ctx, panelNotesID, snap.Approval.ContentHash); err != nil {
		t.Fatal(err)
	}
	if _, err := pluginsSvc.SetEnabled(ctx, panelNotesID, true); err != nil {
		t.Fatal(err)
	}
	return &panelAPI{t: t, url: info.HTTPURL, token: info.AuthToken, plugins: pluginsSvc}
}

func (a *panelAPI) do(method, path, token string, body any) (*http.Response, string) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.url+path, reader)
	if err != nil {
		a.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return resp, string(raw)
}

func (a *panelAPI) sessions(suffix string) string {
	return "/api/v1/plugins/" + panelNotesID + "/panel-sessions" + suffix
}

func (a *panelAPI) open(body map[string]any) openedPanel {
	a.t.Helper()
	resp, raw := a.do(http.MethodPost, a.sessions(""), a.token, body)
	var opened openedPanel
	if err := json.Unmarshal([]byte(raw), &opened); err != nil || resp.StatusCode != http.StatusCreated {
		a.t.Fatalf("open: %d %s", resp.StatusCode, raw)
	}
	return opened
}

func (a *panelAPI) want(status int, code string) func(*http.Response, string) {
	return func(resp *http.Response, raw string) {
		a.t.Helper()
		if resp.StatusCode != status || !strings.Contains(raw, code) {
			a.t.Fatalf("got %d %s, want %d %s", resp.StatusCode, raw, status, code)
		}
	}
}

func TestPanelSessionEndpoints(t *testing.T) {
	a := newPanelAPI(t, nil)

	a.want(401, "")(a.do(http.MethodPost, a.sessions(""), "", map[string]any{"panel_id": "main"}))
	a.want(404, "not_found")(a.do(http.MethodPost, a.sessions(""), a.token, map[string]any{"panel_id": "nope"}))

	main := a.open(map[string]any{"panel_id": "main", "project_id": "proj_1"})
	if main.Kind != "components" || !strings.HasPrefix(main.URL, "/api/v1/plugin-panels/") {
		t.Fatalf("opened = %+v", main)
	}
	call, check := a.sessions("/"+main.SessionID+"/call"), a.sessions("/"+main.SessionID+"/check")

	a.want(401, "")(a.do(http.MethodPost, call, "", map[string]any{"command": "storage.get"}))
	a.want(200, `"value":null`)(a.do(http.MethodPost, call, a.token, map[string]any{"command": "storage.get", "params": map[string]any{"key": "k"}}))
	a.want(200, `"content":"text"`)(a.do(http.MethodPost, call, a.token, map[string]any{"command": "files.read", "params": map[string]any{"path": "a.txt"}}))
	a.want(400, "")(a.do(http.MethodPost, call, a.token, map[string]any{}))
	a.want(403, "permission_denied")(a.do(http.MethodPost, check, a.token, map[string]any{"command": "clipboard.write"}))

	a.want(204, "")(a.do(http.MethodDelete, a.sessions("/"+main.SessionID), a.token, nil))
	a.want(410, "session_ended")(a.do(http.MethodPost, call, a.token, map[string]any{"command": "storage.get", "params": map[string]any{"key": "k"}}))
	a.want(410, "session_ended")(a.do(http.MethodGet, main.URL, "", nil))
}

func TestPanelSessionRootComesFromProjectAndWorktree(t *testing.T) {
	a := newPanelAPI(t, nil)
	read := func(body map[string]any) (*http.Response, string) {
		t.Helper()
		session := a.open(body)
		return a.do(http.MethodPost, a.sessions("/"+session.SessionID+"/call"), a.token,
			map[string]any{"command": "files.read", "params": map[string]any{"path": "a.note"}})
	}
	a.want(200, `"content":"project"`)(read(map[string]any{"panel_id": "main", "project_id": "proj_1"}))
	a.want(200, `"content":"worktree"`)(read(map[string]any{"panel_id": "main", "project_id": "proj_1", "worktree_id": "wt_1"}))
	a.want(200, `"content":"worktree"`)(read(map[string]any{"renderer_id": "text", "project_id": "proj_1", "worktree_id": "wt_1", "path": "a.note"}))

	for name, refused := range map[string]struct {
		body   map[string]any
		status int
	}{
		"worktree of another project": {map[string]any{"panel_id": "main", "project_id": "proj_2", "worktree_id": "wt_1"}, 404},
		"unknown project":             {map[string]any{"panel_id": "main", "project_id": "proj_9"}, 404},
		"worktree without a project":  {map[string]any{"panel_id": "main", "worktree_id": "wt_1"}, 400},
		"path with a panel":           {map[string]any{"panel_id": "main", "project_id": "proj_1", "path": "a.note"}, 400},
		"path of another type":        {map[string]any{"renderer_id": "text", "project_id": "proj_1", "path": "a.txt"}, 403},
		"path without a project":      {map[string]any{"renderer_id": "text", "path": "a.note"}, 400},
	} {
		resp, raw := a.do(http.MethodPost, a.sessions(""), a.token, refused.body)
		if resp.StatusCode != refused.status {
			t.Errorf("%s: %d %s", name, resp.StatusCode, raw)
		}
	}
}

func TestPanelPagesOverHTTP(t *testing.T) {
	a := newPanelAPI(t, nil)
	page := a.open(map[string]any{"panel_id": "page"})
	folder := strings.TrimSuffix(page.URL, "page/_conduit.html")

	resp, raw := a.do(http.MethodGet, page.URL, "", nil)
	policy := resp.Header.Values("Content-Security-Policy")
	if resp.StatusCode != 200 || len(policy) != 1 || !strings.Contains(raw, "importmap") {
		t.Fatalf("page: %d %v", resp.StatusCode, policy)
	}
	for _, want := range []string{"sandbox allow-scripts;", "connect-src " + a.url + folder + " wails://", "default-src 'none'"} {
		if !strings.Contains(policy[0], want) {
			t.Errorf("policy %q has no %q", policy[0], want)
		}
	}
	for name, want := range map[string]string{
		"Content-Type": "text/html; charset=utf-8", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
		"Referrer-Policy": "no-referrer", "Access-Control-Allow-Origin": "*", "Access-Control-Allow-Credentials": "",
		"X-DNS-Prefetch-Control": "off",
	} {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	resp, raw = a.do(http.MethodGet, folder+"page/main.ts", "", nil)
	if resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || strings.Contains(raw, "HTMLElement") {
		t.Errorf("module: %s %s", resp.Header.Get("Content-Type"), raw)
	}

	// The token of the app gives nothing more than the ticket.
	a.want(404, "")(a.do(http.MethodGet, folder+"plugin.txt", a.token, nil))
	a.want(405, "")(a.do(http.MethodPost, page.URL, a.token, map[string]any{}))
	for _, path := range []string{folder, folder + "..%2f..%2fbootstrap", folder + "../../health", folder + "page//main.ts", "/api/v1/plugin-panels/", "/api/v1/plugin-panels/x"} {
		resp, raw := a.do(http.MethodGet, path, a.token, nil)
		if resp.StatusCode != 404 || resp.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("%s: %d %s", path, resp.StatusCode, raw)
		}
	}
}

// The app loads panels through the handler of the desktop window.
func TestPanelPagesThroughTheAppHandler(t *testing.T) {
	a := newPanelAPI(t, nil)
	page := a.open(map[string]any{"panel_id": "page"})
	app := views.Handler("en", views.WithBootstrapFunc(func() views.BootstrapConfig {
		return views.BootstrapConfig{HTTPURL: a.url, AuthToken: a.token}
	}))
	req := httptest.NewRequest(http.MethodGet, page.URL, nil)
	req.Host = "wails.localhost"
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	policy := rec.Header().Values("Content-Security-Policy")
	want := " wails://wails.localhost" + strings.TrimSuffix(page.URL, "page/_conduit.html") + " blob:"
	if rec.Code != 200 || len(policy) != 1 || !strings.Contains(policy[0], want) {
		t.Fatalf("%d %q, want %q", rec.Code, policy, want)
	}
}

func TestDisablingAPluginEndsItsPanels(t *testing.T) {
	a := newPanelAPI(t, nil)
	main := a.open(map[string]any{"panel_id": "main"})
	if _, err := a.plugins.SetEnabled(context.Background(), panelNotesID, false); err != nil {
		t.Fatal(err)
	}
	a.want(410, "session_ended")(a.do(http.MethodGet, main.URL, "", nil))
	a.want(409, "plugin_disabled")(a.do(http.MethodPost, a.sessions(""), a.token, map[string]any{"panel_id": "main"}))
}

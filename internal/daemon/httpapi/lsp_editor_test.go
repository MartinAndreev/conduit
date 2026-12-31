//go:build unix

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	applsp "github.com/MartinAndreev/conduit/internal/app/lsp"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	workspacequeries "github.com/MartinAndreev/conduit/internal/app/workspace/queries"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
)

type staticWSProjectResolver struct{ path string }

func (r staticWSProjectResolver) ProjectCanonicalPath(_ context.Context, _ string) (string, bool, error) {
	return r.path, true, nil
}

func TestEditorSaveSearchAndLSPHTTPAPI(t *testing.T) {
	ctx := context.Background()
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "go.mod"), []byte("module example.com/editorapi\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "hello.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-editor-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	projRes := staticWSProjectResolver{path: workDir}
	wb := appworkspace.NewWorkbench(appworkspace.Config{
		Projects: projRes,
		FS:       workspaceinfra.FSAdapter{},
		Git:      workspaceinfra.GitDiffAdapter{},
	})
	lspSvc := applsp.NewService(applsp.Config{
		Roots: workspacequeries.WorktreeRootResolver{Projects: projRes},
	})

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:    testDataDirLocker{paths: paths},
		Workbench: wb,
		LSP:       lspSvc,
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
			t.Errorf("expected clean daemon shutdown draining LSP: %+v", report)
		}
	}()

	doJSON := func(method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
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

	// 1. PUT /api/v1/projects/proj_1/file -> atomic save inside worktree.
	newBody := "package main\n\nconst Greeting = \"CONDUIT_EDITOR_SEARCH_TOKEN\"\n\nfunc main() {}\n"
	resp, raw := doJSON(http.MethodPut, "/api/v1/projects/proj_1/file", map[string]any{
		"path":    "hello.go",
		"content": newBody,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "CONDUIT_EDITOR_SEARCH_TOKEN") {
		t.Fatalf("save file failed: status=%d body=%s", resp.StatusCode, raw)
	}

	// 2. Reject path traversal on save.
	resp, _ = doJSON(http.MethodPut, "/api/v1/projects/proj_1/file", map[string]any{
		"path":    "../escape.txt",
		"content": "nope",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on path traversal save, got %d", resp.StatusCode)
	}

	// 3. GET /api/v1/projects/proj_1/search?q=CONDUIT_EDITOR_SEARCH_TOKEN -> finds line 3.
	resp, raw = doJSON(http.MethodGet, "/api/v1/projects/proj_1/search?q=CONDUIT_EDITOR_SEARCH_TOKEN", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"line":3`) {
		t.Fatalf("search failed: status=%d body=%s", resp.StatusCode, raw)
	}

	// 4. GET /api/v1/lsp/profiles -> returns gopls + built-in profiles.
	resp, raw = doJSON(http.MethodGet, "/api/v1/lsp/profiles?project_id=proj_1", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"id":"gopls"`) {
		t.Fatalf("lsp profiles failed: status=%d body=%s", resp.StatusCode, raw)
	}
}

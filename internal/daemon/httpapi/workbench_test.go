package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appworkspace "github.com/MartinAndreev/conduit/internal/app/workspace"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	projectstatesvc "github.com/MartinAndreev/conduit/internal/projectstate/service"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspaceinfra"
)

func TestWorkbenchCQRSControllersAndCORS(t *testing.T) {
	ctx := context.Background()
	repoRoot := initHTTPGitRepo(t)
	if err := os.WriteFile(filepath.Join(repoRoot, "README.md"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	stateSvc := projectstatesvc.Service{
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
		Telemetry:     store.Telemetry(),
		WorktreeCache: store.WorktreeCache(),
		CrossLinks:    store.CrossLinks(),
	}

	// Seed one telemetry event so quota summary returns real data.
	_, err = stateSvc.RecordTelemetry(ctx, projectstatesvc.RecordTelemetryRequest{
		ProjectID:    "proj_wb",
		HarnessID:    "claude",
		EventKind:    projectstate.TelemetryTurn,
		InputTokens:  1200,
		OutputTokens: 450,
		CostMicroUSD: 18500,
		DurationMS:   950,
		ObservedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed telemetry: %v", err)
	}

	wb := appworkspace.NewWorkbench(appworkspace.Config{
		Projects:      staticRepoResolver{"proj_wb": repoRoot},
		FS:            workspaceinfra.FSAdapter{},
		Git:           workspaceinfra.GitDiffAdapter{},
		WorktreeCache: store.WorktreeCache(),
		Todos:         store.Todos(),
		Handovers:     store.Handovers(),
		Notes:         store.Notes(),
		Verifications: store.Verifications(),
		Telemetry:     store.Telemetry(),
		CrossLinks:    store.CrossLinks(),
		Memory:        store.MemoryReader(),
		StateService:  stateSvc,
	})

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-wb-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:    testDataDirLocker{paths: paths},
		Workbench: wb,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	doReq := func(method, path string, body any, origin string) *http.Response {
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
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. CORS preflight for Wails WKWebView origin.
	pre := doReq(http.MethodOptions, "/api/v1/projects/proj_wb/files", nil, "wails://wails.localhost")
	pre.Body.Close()
	if pre.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 preflight, got %d", pre.StatusCode)
	}
	if got := pre.Header.Get("Access-Control-Allow-Origin"); got != "wails://wails.localhost" {
		t.Fatalf("expected CORS allow origin wails://wails.localhost, got %q", got)
	}

	// 2. File tree + file preview + path traversal rejection.
	treeResp := doReq(http.MethodGet, "/api/v1/projects/proj_wb/files", nil, "http://localhost:5173")
	defer treeResp.Body.Close()
	if treeResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /files status %d", treeResp.StatusCode)
	}
	var tree workspace.FileTreeResponse
	if err := json.NewDecoder(treeResp.Body).Decode(&tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Entries) == 0 || tree.Entries[0].Name != "README.md" {
		t.Fatalf("unexpected tree entries: %+v", tree.Entries)
	}

	denied := doReq(http.MethodGet, "/api/v1/projects/proj_wb/file?path=../../etc/passwd", nil, "")
	denied.Body.Close()
	if denied.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for traversal, got %d", denied.StatusCode)
	}

	// 3. Live git changes & diff queries.
	chgResp := doReq(http.MethodGet, "/api/v1/projects/proj_wb/changes", nil, "")
	defer chgResp.Body.Close()
	var chg workspace.ChangesSummary
	if err := json.NewDecoder(chgResp.Body).Decode(&chg); err != nil {
		t.Fatal(err)
	}
	if len(chg.Changes) != 1 || chg.Changes[0].Path != "README.md" {
		t.Fatalf("unexpected changes: %+v", chg)
	}

	diffResp := doReq(http.MethodGet, "/api/v1/projects/proj_wb/diff?path=README.md", nil, "")
	defer diffResp.Body.Close()
	var diff workspace.FileDiff
	if err := json.NewDecoder(diffResp.Body).Decode(&diff); err != nil {
		t.Fatal(err)
	}
	if diff.Additions != 1 || len(diff.Hunks) == 0 {
		t.Fatalf("unexpected diff: %+v", diff)
	}

	// 4. TODO CQRS command + query roundtrip.
	createTodo := doReq(http.MethodPost, "/api/v1/projects/proj_wb/threads/thr_1/todos", map[string]any{
		"title": "Verify Wails SPA build",
	}, "")
	defer createTodo.Body.Close()
	if createTodo.StatusCode != http.StatusCreated {
		t.Fatalf("POST todos status %d", createTodo.StatusCode)
	}
	var createdTodo projectstate.Todo
	if err := json.NewDecoder(createTodo.Body).Decode(&createdTodo); err != nil {
		t.Fatal(err)
	}

	patchTodo := doReq(http.MethodPatch, "/api/v1/projects/proj_wb/threads/thr_1/todos/"+createdTodo.ID, map[string]any{
		"status":           "done",
		"expected_version": createdTodo.Version,
	}, "")
	defer patchTodo.Body.Close()
	if patchTodo.StatusCode != http.StatusOK {
		t.Fatalf("PATCH todo status %d", patchTodo.StatusCode)
	}

	// 5. Note CQRS command + query roundtrip.
	createNote := doReq(http.MethodPost, "/api/v1/projects/proj_wb/notes", map[string]any{
		"title":   "Architecture Notes",
		"content": "# Workbench\nCQRS controllers separated.",
		"pinned":  true,
	}, "")
	defer createNote.Body.Close()
	if createNote.StatusCode != http.StatusCreated {
		t.Fatalf("POST notes status %d", createNote.StatusCode)
	}

	// 6. Quota telemetry query.
	quotaResp := doReq(http.MethodGet, "/api/v1/telemetry/quota?window=day&project_id=proj_wb", nil, "")
	defer quotaResp.Body.Close()
	if quotaResp.StatusCode != http.StatusOK {
		t.Fatalf("GET quota status %d", quotaResp.StatusCode)
	}
	var quota struct {
		Window    string `json:"window"`
		Summaries []struct {
			HarnessID   string `json:"harness_id"`
			InputTokens int64  `json:"input_tokens"`
		} `json:"summaries"`
	}
	if err := json.NewDecoder(quotaResp.Body).Decode(&quota); err != nil {
		t.Fatal(err)
	}
	if len(quota.Summaries) != 1 || quota.Summaries[0].HarnessID != "claude" || quota.Summaries[0].InputTokens != 1200 {
		t.Fatalf("unexpected quota response: %+v", quota)
	}
}

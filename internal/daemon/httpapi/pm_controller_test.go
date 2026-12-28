package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppm "github.com/MartinAndreev/conduit/internal/app/pm"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/pminfra"
)

type staticPMProjectRoots map[string]string

func (m staticPMProjectRoots) ResolveProjectRoot(_ context.Context, projectID string) (string, error) {
	if p, ok := m[projectID]; ok {
		return p, nil
	}
	return "", os.ErrNotExist
}

func TestPMHTTPControllersSpecKitStoryViewerLifecycle(t *testing.T) {
	ctx := context.Background()
	home := shortHomeDir(t, "cnd-pm-*")
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatalf("resolve paths: %v", err)
	}

	repo := t.TempDir()
	specDir := filepath.Join(repo, "specs", "020-pm-plugins")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(specDir, "spec.md"), []byte("# 020 PM Plugins\n\nStory Viewer spec.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(specDir, "tasks.md"), []byte("- [x] Adapter\n- [ ] Viewer\n"), 0o644)

	plugSvc := appplugins.NewService(appplugins.Config{})
	plugSvc.RegisterBuiltinPM("conduit.speckit", pminfra.NewSpecKitProvider(pminfra.SpecKitOptions{}))
	pmSvc := apppm.NewService(apppm.Config{
		Projects: staticPMProjectRoots{"proj-1": repo},
		Plugins:  plugSvc,
	})

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     realLocker{paths: paths},
		ListenAddr: "127.0.0.1:0",
		Plugins:    plugSvc,
		PM:         pmSvc,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("daemon.Start: %v", err)
	}
	defer func() { _ = svc.Shutdown(context.Background()) }()

	doReq := func(method, target string, payload any) *http.Response {
		t.Helper()
		var body *bytes.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		} else {
			body = bytes.NewReader(nil)
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+target, body)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("http do: %v", err)
		}
		return resp
	}

	// 1. List providers
	resp := doReq(http.MethodGet, "/api/v1/pm/providers", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /pm/providers, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 2. List stories for speckit
	resp = doReq(http.MethodGet, "/api/v1/pm/stories?provider=speckit&project_id=proj-1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /pm/stories, got %d", resp.StatusCode)
	}
	var listRes apppm.ListStoriesResult
	if err := json.NewDecoder(resp.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	resp.Body.Close()
	if len(listRes.Stories) != 1 || listRes.Stories[0].Key != "SPEC-020" {
		t.Fatalf("unexpected stories: %+v", listRes.Stories)
	}
	storyID := listRes.Stories[0].ID

	// 3. Post inline comment
	resp = doReq(http.MethodPost, "/api/v1/pm/story/comments", map[string]any{
		"project_id": "proj-1",
		"provider":   "speckit",
		"story_id":   storyID,
		"body":       "Inline comment from HTTP test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for /pm/story/comments, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 4. Toggle task 1 -> Done (100%)
	resp = doReq(http.MethodPost, "/api/v1/pm/story/tasks/toggle", map[string]any{
		"project_id": "proj-1",
		"story_id":   storyID,
		"task_index": 1,
		"done":       true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /pm/story/tasks/toggle, got %d", resp.StatusCode)
	}
	var toggled apppm.StoryDetail
	if err := json.NewDecoder(resp.Body).Decode(&toggled); err != nil {
		t.Fatalf("decode toggled: %v", err)
	}
	resp.Body.Close()
	if toggled.SpecTasks == nil || toggled.SpecTasks.Percent != 100 || len(toggled.Comments) != 1 {
		t.Fatalf("unexpected toggled story detail: %+v", toggled)
	}

	// 5. Get story detail via query route
	q := url.Values{"provider": {"speckit"}, "project_id": {"proj-1"}, "story_id": {storyID}}
	resp = doReq(http.MethodGet, "/api/v1/pm/story?"+q.Encode(), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /pm/story, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

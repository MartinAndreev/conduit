package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	apppr "github.com/MartinAndreev/conduit/internal/app/pullrequests"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/githostinfra"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

type stubPRProjectRoot struct{}

func (stubPRProjectRoot) ResolveProjectRoot(context.Context, string) (string, error) {
	return "/tmp/pr-test-repo", nil
}

type stubPRRemotes struct{ remote apppr.DetectedRemote }

func (s stubPRRemotes) DetectRemote(context.Context, string) (apppr.DetectedRemote, error) {
	return s.remote, nil
}
func (s stubPRRemotes) CurrentBranch(context.Context, string) (string, error) {
	return "feat/pr-panel", nil
}
func (s stubPRRemotes) DefaultBaseBranch(context.Context, string) string { return "main" }

func TestPullRequestHTTPControllerMonitorActionsAndHumanOnlyMerge(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/pulls":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 1, "number": 7, "title": "Add PR panel", "state": "open", "draft": false,
					"head": map[string]any{"ref": "feat/pr-panel", "sha": "abc111"},
					"base": map[string]any{"ref": "main"}, "html_url": "https://github.com/acme/web/pull/7",
					"user": map[string]any{"login": "martin"}, "updated_at": now,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/pulls/7":
			mergeable := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 1, "number": 7, "title": "Add PR panel", "state": "open", "draft": false,
				"mergeable": mergeable, "mergeable_state": "clean",
				"head": map[string]any{"ref": "feat/pr-panel", "sha": "abc111"},
				"base": map[string]any{"ref": "main"}, "html_url": "https://github.com/acme/web/pull/7",
				"user": map[string]any{"login": "martin"}, "updated_at": now,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/commits/abc111/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"check_runs": []map[string]any{{"id": 50, "name": "CI", "status": "completed", "conclusion": "success"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/commits/abc111/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "success", "statuses": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/pulls/7/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/web/issues/7/comments":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/web/issues/7/comments":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 99, "body": req["body"], "user": map[string]any{"login": "martin"}, "created_at": now,
			})
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/web/pulls/7/merge":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"merged": true, "sha": "deadbeef", "message": "Merged",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghMock.Close()

	pluginsSvc := appplugins.NewService(appplugins.Config{})
	pluginsSvc.RegisterBuiltinGitHost("conduit.github", githostinfra.NewGitHubProvider(githostinfra.ProviderOptions{
		BaseURL:      ghMock.URL,
		HTTPClient:   ghMock.Client(),
		ResolveToken: func(context.Context) (string, error) { return "test-token", nil },
	}))

	prSvc := apppr.NewService(apppr.Config{
		Projects: stubPRProjectRoot{},
		Remotes: stubPRRemotes{remote: apppr.DetectedRemote{
			PluginID: "conduit.github", ProviderName: "github", Host: "github.com", Repo: "acme/web",
		}},
		Plugins: pluginsSvc,
	})

	homeDir := shortHomeDir(t, "cnd-pr-*")
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	dsvc, err := appdaemon.New(appdaemon.Config{
		Locker:       realLocker{paths: paths},
		Plugins:      pluginsSvc,
		PullRequests: prSvc,
	})
	if err != nil {
		t.Fatalf("appdaemon.New: %v", err)
	}
	srv := httpapi.NewServer(dsvc, httpapi.Options{})
	info, err := dsvc.Start(context.Background(), srv)
	if err != nil {
		t.Fatalf("dsvc.Start: %v", err)
	}
	defer func() { _ = dsvc.Shutdown(context.Background()) }()

	doReq := func(method, path string, body any, headers map[string]string) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, err := http.NewRequest(method, info.HTTPURL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Monitor returns live PR + passing CI
	monResp := doReq(http.MethodGet, "/api/v1/projects/proj-1/pr-monitor?thread_id=thr-1", nil, nil)
	defer monResp.Body.Close()
	if monResp.StatusCode != http.StatusOK {
		t.Fatalf("pr-monitor status=%d", monResp.StatusCode)
	}
	var view apppr.MonitorView
	if err := json.NewDecoder(monResp.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if len(view.PullRequests) != 1 || view.PullRequests[0].PR.Number != 7 || view.PullRequests[0].CI.Overall != "passing" {
		t.Fatalf("unexpected monitor view: %+v", view)
	}

	// 2. Post PR comment
	cmtResp := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/comments", map[string]any{
		"body": "LGTM!",
	}, nil)
	defer cmtResp.Body.Close()
	if cmtResp.StatusCode != http.StatusCreated {
		t.Fatalf("reply comment status=%d", cmtResp.StatusCode)
	}

	// 2b. CORS preflight for /merge allows X-Conduit-Actor header
	preflight := doReq(http.MethodOptions, "/api/v1/projects/proj-1/pull-requests/7/merge", nil, map[string]string{
		"Origin":                         "http://localhost:5173",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "Authorization, Content-Type, X-Conduit-Actor",
	})
	allowHeaders := preflight.Header.Get("Access-Control-Allow-Headers")
	preflight.Body.Close()
	if preflight.StatusCode != http.StatusNoContent || !bytes.Contains([]byte(allowHeaders), []byte("X-Conduit-Actor")) {
		t.Fatalf("CORS preflight missing X-Conduit-Actor: status=%d allow=%q", preflight.StatusCode, allowHeaders)
	}

	// 3. Merge WITHOUT human header is forbidden (403)
	botMerge := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/merge", map[string]any{
		"method":        "squash",
		"confirm_human": true,
		"merge_token":   "fake",
	}, map[string]string{"X-Conduit-Actor": "bot"})
	botMerge.Body.Close()
	if botMerge.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bot merge, got %d", botMerge.StatusCode)
	}

	// 4. Direct merge WITHOUT server-issued merge_token is forbidden (403)
	noToken := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/merge", map[string]any{
		"method":        "squash",
		"confirm_human": true,
	}, map[string]string{"X-Conduit-Actor": "human"})
	noToken.Body.Close()
	if noToken.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for missing merge_token, got %d", noToken.StatusCode)
	}

	// 5. Two-phase human merge intent -> explicit confirmed merge succeeds (200)
	intentResp := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/merge-intent", map[string]any{
		"method":            "squash",
		"expected_head_sha": "abc111",
	}, map[string]string{"X-Conduit-Actor": "human"})
	defer intentResp.Body.Close()
	if intentResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for merge-intent, got %d", intentResp.StatusCode)
	}
	var intent apppr.HumanMergeIntent
	if err := json.NewDecoder(intentResp.Body).Decode(&intent); err != nil || intent.MergeToken == "" {
		t.Fatalf("unexpected merge intent: err=%v intent=%+v", err, intent)
	}

	humanMerge := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/merge", map[string]any{
		"method":            "squash",
		"expected_head_sha": "abc111",
		"merge_token":       intent.MergeToken,
		"confirm_human":     true,
	}, map[string]string{"X-Conduit-Actor": "human"})
	defer humanMerge.Body.Close()
	if humanMerge.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for human merge, got %d", humanMerge.StatusCode)
	}
	var mres plugins.MergeResult
	if err := json.NewDecoder(humanMerge.Body).Decode(&mres); err != nil || !mres.Merged {
		t.Fatalf("unexpected merge result: err=%v res=%+v", err, mres)
	}

	// 6. Replaying consumed merge_token is forbidden (403)
	replay := doReq(http.MethodPost, "/api/v1/projects/proj-1/pull-requests/7/merge", map[string]any{
		"method":        "squash",
		"merge_token":   intent.MergeToken,
		"confirm_human": true,
	}, map[string]string{"X-Conduit-Actor": "human"})
	replay.Body.Close()
	if replay.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for replayed merge_token, got %d", replay.StatusCode)
	}
}

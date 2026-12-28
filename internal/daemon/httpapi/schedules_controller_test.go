package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appschedules "github.com/MartinAndreev/conduit/internal/app/schedules"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/schedules"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type stubScheduleExecutor struct{}

func (stubScheduleExecutor) ExecuteReadOnlyDigest(_ context.Context, req appschedules.RunExecutionRequest) (appschedules.RunExecutionResult, error) {
	return appschedules.RunExecutionResult{
		ThreadID:     "th-digest",
		Summary:      "Digest OK for " + req.Task.Name,
		InputTokens:  500,
		OutputTokens: 150,
		CostMicroUSD: 900,
	}, nil
}

func (stubScheduleExecutor) ExecuteActionWorktree(_ context.Context, req appschedules.RunExecutionRequest) (appschedules.RunExecutionResult, error) {
	return appschedules.RunExecutionResult{
		ThreadID:     "th-auto",
		WorktreeID:   "wt-auto-isolated",
		DraftPRURL:   "https://github.com/acme/repo/pull/55",
		Summary:      "Draft PR ready for " + req.Task.Name,
		InputTokens:  1500,
		OutputTokens: 600,
		CostMicroUSD: 4000,
	}, nil
}

func TestScheduleHTTPControllersCRUDRunNowAndPauseAll(t *testing.T) {
	ctx := context.Background()
	home := shortHomeDir(t, "cnd-sched-*")
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatalf("resolve paths: %v", err)
	}
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	schedSvc := appschedules.NewService(appschedules.Config{
		Store:    store.Schedules(),
		Executor: stubScheduleExecutor{},
	})
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     realLocker{paths: paths},
		ListenAddr: "127.0.0.1:0",
		Schedules:  schedSvc,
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

	// 1. Create a global schedule with run_on_wake
	resp := doReq(http.MethodPost, "/api/v1/schedules", map[string]any{
		"scope":          "global",
		"name":           "Daily PR Digest",
		"prompt":         "Summarize open PRs",
		"target_bot_id":  "assistant",
		"execution_mode": "read_only",
		"wake_policy":    "run_on_wake",
		"spec": map[string]any{
			"kind":     "daily",
			"timezone": "UTC",
			"hour":     9,
			"minute":   0,
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 create, got %d", resp.StatusCode)
	}
	var created schedules.ScheduledTask
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	resp.Body.Close()

	// 2. Manual Run Now
	resp = doReq(http.MethodPost, "/api/v1/schedules/"+created.ID+"/run", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 run-now, got %d", resp.StatusCode)
	}
	var run schedules.ScheduleRun
	if err := json.NewDecoder(resp.Body).Decode(&run); err != nil {
		t.Fatalf("decode run: %v", err)
	}
	resp.Body.Close()
	if run.Status != schedules.RunCompleted || run.InputTokens != 500 {
		t.Fatalf("unexpected run: %+v", run)
	}

	// 3. List runs
	resp = doReq(http.MethodGet, "/api/v1/schedules/runs?schedule_id="+created.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 list runs, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 4. Pause All Automations
	resp = doReq(http.MethodPost, "/api/v1/schedules/pause-all", map[string]any{"paused": true})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 pause-all, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 5. Delete schedule
	resp = doReq(http.MethodDelete, "/api/v1/schedules/"+created.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 delete, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

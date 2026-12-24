package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	appautomations "github.com/MartinAndreev/conduit/internal/app/automations"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appschedules "github.com/MartinAndreev/conduit/internal/app/schedules"
	"github.com/MartinAndreev/conduit/internal/automations"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type stubAutoLocker struct{}

func (stubAutoLocker) Acquire(context.Context) (appdaemon.LockHandle, error) {
	return stubAutoLockHandle{}, nil
}

type stubAutoLockHandle struct{}

func (stubAutoLockHandle) PrepareUnixSocket(context.Context) (string, error) { return "", nil }
func (stubAutoLockHandle) PublishDescriptor(context.Context, domaindaemon.RuntimeInfo) error {
	return nil
}
func (stubAutoLockHandle) CleanupArtifacts(context.Context) error { return nil }
func (stubAutoLockHandle) Release() error                         { return nil }

type stubAutomationExecutor struct {
	calls int
}

func (s *stubAutomationExecutor) ExecuteRule(_ context.Context, req appautomations.ExecuteRuleRequest) (appautomations.ExecuteRuleResult, error) {
	s.calls++
	return appautomations.ExecuteRuleResult{
		ThreadID: req.Event.ThreadID,
		Summary:  "Executed " + req.Rule.Name + " for @" + req.TargetBotID,
	}, nil
}

func TestAutomationsHTTPCRUDLoopGuardAndPauseAll(t *testing.T) {
	ctx := context.Background()
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "http-auto.db"))
	if err != nil {
		t.Fatalf("open turso: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
	exec := &stubAutomationExecutor{}
	schedSvc := appschedules.NewService(appschedules.Config{
		Store: store.Schedules(),
		Now:   func() time.Time { return now },
	})
	autoSvc := appautomations.NewService(appautomations.Config{
		Store:    store.Automations(),
		Executor: exec,
		Now:      func() time.Time { return now },
		OnGlobalPausedChanged: func(_ context.Context, paused bool) {
			schedSvc.SetGlobalPaused(paused)
		},
	})

	daemonSvc, err := appdaemon.New(appdaemon.Config{
		Locker:      stubAutoLocker{},
		Schedules:   schedSvc,
		Automations: autoSvc,
	})
	if err != nil {
		t.Fatalf("new daemon: %v", err)
	}
	srv := NewServer(daemonSvc, Options{})
	token := daemonSvc.RuntimeInfo().AuthToken
	handler := srv.routes()

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create event trigger rule
	createRec := doReq(http.MethodPost, "/api/v1/automations/rules", map[string]any{
		"name":                  "Coder -> Reviewer",
		"project_id":            "proj-1",
		"trigger_kind":          "on_task_completed",
		"filter":                map[string]any{"source_bot_id": "coder"},
		"target_bot_id":         "reviewer",
		"cooldown_seconds":      60,
		"max_triggers_per_hour": 5,
		"max_chain_depth":       2,
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create rule status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	var created automations.Rule
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// 2. Dispatch first event -> executed
	evBody := map[string]any{
		"trigger_kind":  "on_task_completed",
		"project_id":    "proj-1",
		"thread_id":     "thr-1",
		"source_bot_id": "coder",
		"success":       true,
	}
	ev1 := doReq(http.MethodPost, "/api/v1/automations/events", evBody)
	if ev1.Code != http.StatusOK {
		t.Fatalf("dispatch 1 status = %d, body = %s", ev1.Code, ev1.Body.String())
	}
	if exec.calls != 1 {
		t.Fatalf("exec calls = %d, want 1", exec.calls)
	}

	// 3. Immediate second dispatch on same thread -> cooldown blocks it!
	ev2 := doReq(http.MethodPost, "/api/v1/automations/events", evBody)
	if ev2.Code != http.StatusOK {
		t.Fatalf("dispatch 2 status = %d", ev2.Code)
	}
	var ev2Resp struct {
		Executions []automations.Execution `json:"executions"`
	}
	_ = json.Unmarshal(ev2.Body.Bytes(), &ev2Resp)
	if len(ev2Resp.Executions) != 1 || ev2Resp.Executions[0].Status != automations.ExecSkippedCooldown {
		t.Fatalf("ev2 executions = %+v, want skipped_cooldown", ev2Resp.Executions)
	}

	// 4. Unified Pause All syncs schedulesSvc too
	pauseRec := doReq(http.MethodPost, "/api/v1/automations/pause-all", map[string]any{"paused": true})
	if pauseRec.Code != http.StatusOK {
		t.Fatalf("pause-all status = %d, body = %s", pauseRec.Code, pauseRec.Body.String())
	}
	if !schedSvc.IsGlobalPaused() {
		t.Fatalf("expected schedulesSvc to be globally paused when automations pause-all is toggled")
	}

	// 5. List executions returns 2 records
	listExecs := doReq(http.MethodGet, "/api/v1/automations/executions?rule_id="+created.ID, nil)
	if listExecs.Code != http.StatusOK {
		t.Fatalf("list executions status = %d", listExecs.Code)
	}
	var execList struct {
		Executions []automations.Execution `json:"executions"`
	}
	_ = json.Unmarshal(listExecs.Body.Bytes(), &execList)
	if len(execList.Executions) != 2 {
		t.Fatalf("executions count = %d, want 2", len(execList.Executions))
	}

	// 6. Delete rule
	delRec := doReq(http.MethodDelete, "/api/v1/automations/rules/"+created.ID, nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete rule status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
}

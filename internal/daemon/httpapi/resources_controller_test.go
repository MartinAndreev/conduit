package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appresources "github.com/MartinAndreev/conduit/internal/app/resources"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/sysinfo"
)

func TestSystemResourcesHTTPGetAndEvict(t *testing.T) {
	evictedCalls := 0
	resSvc := appresources.NewService(appresources.Config{
		DaemonPID: 4242,
		CollectMetrics: func(_ context.Context) (sysinfo.SystemMemory, map[int]sysinfo.ProcessStat, error) {
			return sysinfo.SystemMemory{TotalBytes: 8 * 1024 * 1024 * 1024}, map[int]sysinfo.ProcessStat{
				4242: {PID: 4242, PPID: 1, CPUPercent: 2.0, RSSBytes: 64_000_000, Command: "conduit"},
			}, nil
		},
		EvictSession: func(cid, bid string) int {
			if cid == "conv_99" && bid == "coder" {
				evictedCalls++
				return 1
			}
			return 0
		},
	})

	homeDir := shortHomeDir(t, "conduit-res-")
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:    realLocker{paths: paths},
		Resources: resSvc,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	token := svc.RuntimeInfo().AuthToken

	// Unauthorized request must be rejected.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/system/resources", nil)
	recUnauth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthorized, got %d", recUnauth.Code)
	}

	// Authenticated GET returns ResourceSnapshot.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/resources", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}
	var snap appresources.ResourceSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.TotalRSSBytes != 64_000_000 {
		t.Fatalf("expected 64MB RSS, got %d", snap.TotalRSSBytes)
	}

	// Authenticated POST evict-session stops session.
	body := bytes.NewBufferString(`{"conversation_id":"conv_99","bot_id":"coder"}`)
	reqEvict := httptest.NewRequest(http.MethodPost, "/api/v1/system/resources/evict-session", body)
	reqEvict.Header.Set("Authorization", "Bearer "+token)
	reqEvict.Header.Set("Content-Type", "application/json")
	recEvict := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recEvict, reqEvict)
	if recEvict.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on evict, got %d: %s", recEvict.Code, recEvict.Body.String())
	}
	if evictedCalls != 1 {
		t.Fatalf("expected 1 evicted call, got %d", evictedCalls)
	}
}

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	appawake "github.com/MartinAndreev/conduit/internal/app/awake"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
)

type stubAwakeInhibitor struct {
	active       bool
	keepScreenOn bool
}

func (s *stubAwakeInhibitor) Apply(active, keepScreenOn bool) error {
	s.active = active
	s.keepScreenOn = keepScreenOn
	return nil
}
func (s *stubAwakeInhibitor) Supported() bool     { return true }
func (s *stubAwakeInhibitor) BackendName() string { return "stub" }
func (s *stubAwakeInhibitor) Close() error {
	s.active = false
	return nil
}

func TestSystemAwakeHTTPGetAndPut(t *testing.T) {
	homeDir := shortHomeDir(t, "conduit-awake-")
	paths, err := lock.ResolvePaths(context.Background(), func() (string, error) { return homeDir, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	inh := &stubAwakeInhibitor{}
	awakeSvc := appawake.NewService(appawake.Config{
		StatePath: filepath.Join(homeDir, "awake.json"),
		Inhibitor: inh,
	})
	defer func() { _ = awakeSvc.Close() }()

	svc, err := appdaemon.New(appdaemon.Config{
		Locker: realLocker{paths: paths},
		Awake:  awakeSvc,
	})
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	token := svc.RuntimeInfo().AuthToken

	// Unauthorized GET rejected.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/system/awake", nil)
	recUnauth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthorized, got %d", recUnauth.Code)
	}

	// GET returns initial Off · Inactive.
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/system/awake", nil)
	reqGet.Header.Set("Authorization", "Bearer "+token)
	recGet := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", recGet.Code)
	}
	var st appawake.Status
	if err := json.Unmarshal(recGet.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.Mode != appawake.ModeOff || st.Active {
		t.Fatalf("unexpected initial awake status: %+v", st)
	}

	// PUT updates mode=on & keep_screen_on=true.
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/system/awake", bytes.NewBufferString(`{"mode":"on","keep_screen_on":true}`))
	reqPut.Header.Set("Authorization", "Bearer "+token)
	reqPut.Header.Set("Content-Type", "application/json")
	recPut := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recPut, reqPut)
	if recPut.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on PUT, got %d: %s", recPut.Code, recPut.Body.String())
	}
	if err := json.Unmarshal(recPut.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode updated status: %v", err)
	}
	if st.Mode != appawake.ModeOn || !st.KeepScreenOn || !st.Active || st.StatusLabel != "On · Active" {
		t.Fatalf("unexpected updated status: %+v", st)
	}
	if !inh.active || !inh.keepScreenOn {
		t.Fatalf("expected inhibitor updated: %+v", inh)
	}

	// Invalid mode rejected with 400.
	reqBad := httptest.NewRequest(http.MethodPut, "/api/v1/system/awake", bytes.NewBufferString(`{"mode":"turbo"}`))
	reqBad.Header.Set("Authorization", "Bearer "+token)
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid mode, got %d", recBad.Code)
	}
}

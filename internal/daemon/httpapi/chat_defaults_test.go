package httpapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appprojects "github.com/MartinAndreev/conduit/internal/app/projects"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestChatDefaultsAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-defaults-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{Locker: testDataDirLocker{paths: paths}, ListenAddr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "project-settings.json")
	svc.SetProjectSettings(appprojects.NewSettingsStore(path))
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	call := func(method, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/chat/defaults", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		raw, _ := io.ReadAll(rec.Body)
		return rec.Code, strings.TrimSpace(string(raw))
	}

	if code, body := call(http.MethodGet, ""); code != http.StatusOK || body != `{"default_addressing":"all"}` {
		t.Fatalf("GET = %d %s", code, body)
	}
	for _, invalid := range []string{`{"default_addressing":"some"}`, `{"default_addressing":"default_bot"}`, `nope`} {
		if code, body := call(http.MethodPut, invalid); code != http.StatusBadRequest {
			t.Fatalf("PUT %s = %d %s", invalid, code, body)
		}
	}
	want := `{"default_addressing":"default_bot","default_bot_id":"assistant"}`
	if code, body := call(http.MethodPut, want); code != http.StatusOK || body != want {
		t.Fatalf("PUT = %d %s", code, body)
	}
	svc.SetProjectSettings(appprojects.NewSettingsStore(path))
	if code, body := call(http.MethodGet, ""); code != http.StatusOK || body != want {
		t.Fatalf("GET after reload = %d %s", code, body)
	}
}

package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appupdates "github.com/MartinAndreev/conduit/internal/app/updates"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/testtemp"
	"github.com/MartinAndreev/conduit/internal/updates"
	"github.com/MartinAndreev/conduit/internal/updatesinfra"
	"github.com/MartinAndreev/conduit/internal/updatesinfra/updatestest"
)

func TestUpdatesController(t *testing.T) {
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-updates-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(t.Context(), func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	fake := updatestest.NewGitHub(t, "2.0.0", []byte("package"))
	updatesSvc := appupdates.NewService(appupdates.Config{
		Version: "1.0.0", DataDir: paths.DataDir, GitHub: updatesinfra.NewGitHub(fake.Transport),
		Installation: updates.Installation{Kind: updates.InstallCLI, Root: home},
	})
	defer updatesSvc.Close()
	svc, err := appdaemon.New(appdaemon.Config{Locker: testDataDirLocker{paths: paths}})
	if err != nil {
		t.Fatal(err)
	}
	info, err := svc.Start(t.Context(), httpapi.NewServer(svc, httpapi.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(t.Context())

	send := func(actor, method, path, body string, status int, contains string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, info.HTTPURL+"/api/v1/updates"+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Conduit-Actor", actor)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		answer, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status || !strings.Contains(string(answer), contains) || !json.Valid(answer) {
			t.Fatalf("%s %s: %d %s, want %d %q", method, path, resp.StatusCode, answer, status, contains)
		}
	}

	send("", http.MethodGet, "", "", http.StatusServiceUnavailable, "updates_unavailable")
	svc.SetUpdates(updatesSvc)
	send("", http.MethodGet, "", "", http.StatusOK, `"current_version":"1.0.0"`)
	send("human", http.MethodPost, "/install", `{"version":"2.0.0"}`, http.StatusConflict, "update_not_offered")
	send("", http.MethodPost, "/check", "", http.StatusOK, `"manual_reason":"cli_only"`)

	for _, actor := range []string{"", "agent", "bot"} {
		send(actor, http.MethodPost, "/install", `{"version":"2.0.0"}`, http.StatusForbidden, "human_approval_required")
		send(actor, http.MethodPost, "/restart", `{"version":"2.0.0"}`, http.StatusForbidden, "human_approval_required")
		send(actor, http.MethodPut, "/settings", `{"automatic":false}`, http.StatusForbidden, "human_approval_required")
		send(actor, http.MethodPut, "/news", `{"version":"1.0.0"}`, http.StatusForbidden, "human_approval_required")
	}
	if !updatesSvc.Status().Automatic {
		t.Error("an agent turned the checks off")
	}

	send("human", http.MethodPost, "/install", `{"version":"2.0.0"}`, http.StatusConflict, "update_manual_only")
	send("human", http.MethodPost, "/restart", `{"version":"2.0.0"}`, http.StatusConflict, "update_not_ready")
	send("human", http.MethodPost, "/install", `{}`, http.StatusBadRequest, "invalid_request")
	send("human", http.MethodPut, "/settings", `{}`, http.StatusBadRequest, "invalid_request")
	send("human", http.MethodPut, "/settings", `{"automatic":false}`, http.StatusOK, `"automatic":false`)
	send("human", http.MethodPut, "/news", `{}`, http.StatusBadRequest, "invalid_request")
	send("human", http.MethodPut, "/news", `{"version":"1.0.0"}`, http.StatusOK, `"seen_news":"1.0.0"`)
}

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestPluginConnectionsController(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-connections-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(paths.DataDir, "plugins", "database")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"schema_version":2,"id":"acme.database","name":"Database",
		"version":"1.0.0","execution":"trusted-process","backend":{"transport":"stdio_jsonrpc","command":"database",
		"connections":{"allow_write_toggle":true,"fields":[{"id":"host","label":"Host","type":"text","required":true},
		{"id":"password","label":"Password","type":"secret","required":true}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	creds := appcredentials.NewService(appcredentials.Config{Store: credentialsinfra.NewMemoryStore()})
	pluginsSvc := appplugins.NewService(appplugins.Config{
		UserPluginsDir: filepath.Join(paths.DataDir, "plugins"), StatePath: filepath.Join(paths.DataDir, "plugins-state.json"), Credentials: creds,
	})
	svc, err := appdaemon.New(appdaemon.Config{Locker: testDataDirLocker{paths: paths}, Credentials: creds, Plugins: pluginsSvc})
	if err != nil {
		t.Fatal(err)
	}
	info, err := svc.Start(ctx, httpapi.NewServer(svc, httpapi.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(ctx)

	const password = "c0rrect-horse"
	actor := "human"
	request := func(want int, method, path string, body any) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+"/api/v1/plugins/acme.database"+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		req.Header.Set("X-Conduit-Actor", actor)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		answer, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, answer)
		}
		if strings.Contains(string(answer), password) || strings.Contains(string(answer), "secret_ref") {
			t.Fatalf("%s %s answers with a secret: %s", method, path, answer)
		}
		return answer
	}
	input := func(host, secret string) map[string]any {
		return map[string]any{"name": "Main", "fields": map[string]any{"host": host}, "secrets": map[string]string{"password": secret}}
	}

	request(http.StatusForbidden, http.MethodPost, "/connections", input("a", password))
	snap, _ := pluginsSvc.Get("acme.database")
	if _, err := pluginsSvc.Approve(ctx, "acme.database", snap.Approval.ContentHash); err != nil {
		t.Fatal(err)
	}

	actor = "bot"
	request(http.StatusForbidden, http.MethodPost, "/connections", input("a", password))
	actor = "human"
	if raw := request(http.StatusBadRequest, http.MethodPost, "/connections", input("", password)); !strings.Contains(string(raw), "connection_field_missing") {
		t.Fatalf("got %s", raw)
	}
	request(http.StatusBadRequest, http.MethodPost, "/connections", map[string]any{"name": 5, "secrets": map[string]string{"password": password}})
	var created plugins.ConnectionView
	if err := json.Unmarshal(request(http.StatusOK, http.MethodPost, "/connections", input("a", password)), &created); err != nil {
		t.Fatal(err)
	}
	if created.Access != plugins.AccessRead || len(created.SecretFields) != 1 {
		t.Fatalf("created %+v", created)
	}
	one := "/connections/" + created.ID

	for _, body := range []map[string]any{{"access": "write"}, {"access": "write", "confirmed": false}} {
		request(http.StatusForbidden, http.MethodPut, one+"/access", body)
	}
	request(http.StatusBadRequest, http.MethodPut, one+"/access", map[string]any{"access": "admin", "confirmed": true})
	actor = "bot"
	request(http.StatusForbidden, http.MethodPut, one+"/access", map[string]any{"access": "write", "confirmed": true})
	request(http.StatusForbidden, http.MethodDelete, one, nil)
	actor = "human"
	request(http.StatusOK, http.MethodPut, one+"/access", map[string]any{"access": "write", "confirmed": true})
	if raw := request(http.StatusOK, http.MethodGet, "/connections", nil); !strings.Contains(string(raw), `"access":"write"`) {
		t.Fatalf("got %s", raw)
	}
	request(http.StatusBadRequest, http.MethodPut, one, input("b", ""))
	moved := map[string]any{"name": "Main", "fields": map[string]any{"host": "b"}}
	if raw := request(http.StatusOK, http.MethodPut, one, moved); strings.Contains(string(raw), `"access":"write"`) {
		t.Fatalf("got %s", raw)
	}
	request(http.StatusNoContent, http.MethodDelete, one, nil)
	request(http.StatusNotFound, http.MethodDelete, one, nil)

	request(http.StatusOK, http.MethodPost, "/connections", input("a", password))
	actor = ""
	if raw := request(http.StatusForbidden, http.MethodDelete, "?delete_data=true", nil); !strings.Contains(string(raw), "human_approval_required") {
		t.Fatalf("got %s", raw)
	}
	if raw := request(http.StatusOK, http.MethodGet, "/connections", nil); !strings.Contains(string(raw), `"Main"`) {
		t.Fatalf("got %s", raw)
	}
	actor = "human"
	request(http.StatusNoContent, http.MethodDelete, "", nil)
}

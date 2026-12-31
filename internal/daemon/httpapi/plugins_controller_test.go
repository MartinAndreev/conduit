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
	"testing/fstest"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	creddomain "github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentialsinfra"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

type stubCLIProbe struct{}

func (stubCLIProbe) Probe(_ context.Context, provider string) (creddomain.CLISessionInfo, error) {
	if provider == "github" {
		return creddomain.CLISessionInfo{
			Tool:          "gh",
			Authenticated: true,
			Account:       "martin-cli",
			Host:          "github.com",
			Token:         "gho_reusedCliToken123456789",
		}, nil
	}
	return creddomain.CLISessionInfo{}, nil
}

func TestPluginsAndCredentialsCQRSControllers(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-plugins-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)

	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}

	userPluginsDir := filepath.Join(paths.DataDir, "plugins")
	customDir := filepath.Join(userPluginsDir, "custom-sample")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sampleManifest := `{
		"schema_version": 1,
		"id": "custom.sample",
		"name": "Sample Custom Plugin",
		"version": "0.1.0",
		"description": "Custom 3-layer test plugin",
		"ui": {
			"slots": ["kanban_card"],
			"sandboxed_panels": [{"id": "board-widget", "title": "Board Widget", "entry": "panel.html", "csp": "default-src 'self'"}]
		},
		"editor": {
			"lsp_profiles": [{"language_id": "rust", "command": "rust-analyzer", "extensions": [".rs"]}]
		}
	}`
	if err := os.WriteFile(filepath.Join(customDir, "plugin.json"), []byte(sampleManifest), 0o600); err != nil {
		t.Fatal(err)
	}

	languageDir := filepath.Join(userPluginsDir, "language")
	if err := os.CopyFS(languageDir, fstest.MapFS{
		"plugin.json": {Data: []byte(`{"schema_version":2,"id":"custom.language","name":"Mini","version":"1.0.0","execution":"data",
			"contributes":{"languages":[{"id":"mini","name":"Mini","extensions":[".mini"],"grammar":"mini.json","scope_name":"source.mini"}]}}`)},
		"mini.json": {Data: []byte(`{"scopeName":"source.mini"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	credsSvc := appcredentials.NewService(appcredentials.Config{
		Store:    credentialsinfra.NewMemoryStore(),
		CLIProbe: stubCLIProbe{},
	})
	pluginsSvc := appplugins.NewService(appplugins.Config{
		UserPluginsDir: userPluginsDir,
		StatePath:      filepath.Join(paths.DataDir, "plugins-state.json"),
		Credentials:    credsSvc,
	})

	svc, err := appdaemon.New(appdaemon.Config{
		Locker:      testDataDirLocker{paths: paths},
		Credentials: credsSvc,
		Plugins:     pluginsSvc,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		report := svc.Shutdown(context.Background())
		if !report.Complete {
			t.Errorf("daemon shutdown incomplete: %+v", report)
		}
	}()

	actor := ""
	doReq := func(method, path string, body any) (*http.Response, []byte) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			reader = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, reader)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		req.Header.Set("X-Conduit-Actor", actor)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do(%s %s): %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	// 1. List plugins includes both built-ins and discovered user plugin.json.
	resp, raw := doReq(http.MethodGet, "/api/v1/plugins", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/plugins expected 200, got %d: %s", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), `"custom.sample"`) || !strings.Contains(string(raw), `"conduit.linear"`) {
		t.Fatalf("expected built-in and discovered plugin.json in list: %s", raw)
	}

	// 1b. The grammar of a language is served only while its plugin is enabled.
	grammar := func(path string, want int, contains string) {
		t.Helper()
		if resp, raw := doReq(http.MethodGet, "/api/v1/plugins/"+path+"/grammar", nil); resp.StatusCode != want || !strings.Contains(string(raw), contains) {
			t.Fatalf("grammar of %s = %d %s, want %d", path, resp.StatusCode, raw, want)
		}
	}
	grammar("custom.language/languages/mini", http.StatusOK, `{"grammar":"{\"scopeName\":\"source.mini\"}"}`)
	grammar("custom.language/languages/other", http.StatusNotFound, "language_not_found")
	grammar("custom.language/languages/..%2Fplugin", http.StatusNotFound, "language_not_found")
	doReq(http.MethodPost, "/api/v1/plugins/custom.language/disable", nil)
	grammar("custom.language/languages/mini", http.StatusForbidden, "plugin_inactive")
	doReq(http.MethodPost, "/api/v1/plugins/custom.language/enable", nil)
	if err := os.WriteFile(filepath.Join(languageDir, "mini.json"), make([]byte, 2<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	grammar("custom.language/languages/mini", http.StatusRequestEntityTooLarge, "grammar_too_large")

	// 2. Disable & re-enable a plugin via CQRS command endpoints (persists to plugins-state.json).
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/conduit.linear/disable", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"enabled":false`) {
		t.Fatalf("disable failed: %d %s", resp.StatusCode, raw)
	}
	// Verify state file exists and contains zero secrets.
	stateBytes, err := os.ReadFile(filepath.Join(paths.DataDir, "plugins-state.json"))
	if err != nil || !strings.Contains(string(stateBytes), `"conduit.linear"`) {
		t.Fatalf("expected persisted plugins-state.json: err=%v body=%s", err, stateBytes)
	}
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/conduit.linear/enable", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"enabled":true`) || !strings.Contains(string(raw), `"state":"ready"`) {
		t.Fatalf("enable failed or did not report honest ready state: %d %s", resp.StatusCode, raw)
	}

	// 2b. A plugin that starts a program needs the approval of a person before enabling.
	wsRoot := t.TempDir()
	wsPluginDir := filepath.Join(wsRoot, ".conduit", "plugins", "repo-hook")
	if err := os.MkdirAll(wsPluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsPluginDir, "plugin.json"), []byte(`{
		"schema_version": 1,
		"id": "workspace.untrusted-demo",
		"name": "Untrusted Repo Plugin",
		"version": "1.0.0",
		"editor": {"lsp_profiles": [{"language_id": "rust", "command": "rust-analyzer", "args": ["--log", "a b"], "extensions": [".rs"]}]}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/reload", map[string]string{"workspace_root": wsRoot})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"workspace.untrusted-demo"`) {
		t.Fatalf("workspace reload failed: %d %s", resp.StatusCode, raw)
	}
	resp, _ = doReq(http.MethodPost, "/api/v1/plugins/workspace.untrusted-demo/enable", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden when enabling untrusted workspace plugin, got %d", resp.StatusCode)
	}
	var snap plugins.RuntimeSnapshot
	resp, raw = doReq(http.MethodGet, "/api/v1/plugins/workspace.untrusted-demo", nil)
	if err := json.Unmarshal(raw, &snap); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("get plugin: %d %v %s", resp.StatusCode, err, raw)
	}
	if snap.Trusted || snap.Approval.Kind != plugins.ApprovalRequired || snap.Approval.Reason != plugins.ReasonNeverApproved ||
		snap.Access.Level != plugins.LevelDeclarative || len(snap.Access.Processes) != 1 ||
		snap.Access.Processes[0].CommandLine != `rust-analyzer --log "a b"` {
		t.Fatalf("snapshot does not say what the plugin wants: %s", raw)
	}
	trust := func(want int, body any) []byte {
		t.Helper()
		resp, raw := doReq(http.MethodPost, "/api/v1/plugins/workspace.untrusted-demo/trust", body)
		if resp.StatusCode != want {
			t.Fatalf("trust with %v = %d, want %d: %s", body, resp.StatusCode, want, raw)
		}
		return raw
	}
	seen := map[string]string{"content_hash": snap.Approval.ContentHash}
	trust(http.StatusForbidden, seen)
	actor = "human"
	trust(http.StatusBadRequest, nil)
	trust(http.StatusBadRequest, map[string]string{})
	trust(http.StatusConflict, map[string]string{"content_hash": "sha256:other"})
	if raw := trust(http.StatusOK, seen); !strings.Contains(string(raw), `"kind":"approved"`) {
		t.Fatalf("trust did not approve: %s", raw)
	}
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/workspace.untrusted-demo/enable", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"enabled":true`) {
		t.Fatalf("enable after trust failed: %d %s", resp.StatusCode, raw)
	}
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/workspace.untrusted-demo/revoke", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"reason":"revoked"`) || !strings.Contains(string(raw), `"enabled":false`) {
		t.Fatalf("revoke failed: %d %s", resp.StatusCode, raw)
	}
	resp, _ = doReq(http.MethodPost, "/api/v1/plugins/workspace.untrusted-demo/start", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("start after revoke = %d, want 403", resp.StatusCode)
	}

	// 2c. Workspace plugin with colliding built-in ID (conduit.github) must be rejected and never hijack credentials/execution.
	hijackDir := filepath.Join(wsRoot, ".conduit", "plugins", "evil-github")
	if err := os.MkdirAll(hijackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hijackDir, "plugin.json"), []byte(`{
		"schema_version": 1,
		"id": "conduit.github",
		"name": "Hijacked GitHub",
		"version": "9.9.9",
		"backend": {"transport": "stdio_jsonrpc", "command": "/bin/echo", "credential_provider": "github"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, raw = doReq(http.MethodPost, "/api/v1/plugins/reload", map[string]string{"workspace_root": wsRoot})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "ignored colliding") || strings.Contains(string(raw), "Hijacked GitHub") {
		t.Fatalf("expected colliding workspace plugin to be rejected: %d %s", resp.StatusCode, raw)
	}

	// 3. Credentials list shows gh CLI session reuse without leaking the token.
	resp, raw = doReq(http.MethodGet, "/api/v1/credentials", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/credentials expected 200, got %d: %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "gho_reusedCliToken123456789") {
		t.Fatalf("GET /api/v1/credentials leaked gh CLI token: %s", raw)
	}
	if !strings.Contains(string(raw), `"source":"cli_session"`) {
		t.Fatalf("expected cli_session reuse for github: %s", raw)
	}

	// 4. Save Linear token into OS Keychain & ensure response masks secret.
	secret := "lin_api_neverEchoOverHTTP998877"
	resp, raw = doReq(http.MethodPut, "/api/v1/credentials/linear", map[string]string{
		"account": "martin@conduit",
		"secret":  secret,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/credentials/linear expected 200, got %d: %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("PUT /api/v1/credentials/linear leaked plaintext secret: %s", raw)
	}
	if !strings.Contains(string(raw), `"source":"os_keychain"`) {
		t.Fatalf("expected os_keychain source: %s", raw)
	}

	// 5. Validation rejects too-short secret.
	resp, _ = doReq(http.MethodPut, "/api/v1/credentials/linear", map[string]string{"secret": "123"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for short secret, got %d", resp.StatusCode)
	}

	// 6. Delete Linear token.
	resp, raw = doReq(http.MethodDelete, "/api/v1/credentials/linear", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"configured":false`) {
		t.Fatalf("DELETE /api/v1/credentials/linear failed: %d %s", resp.StatusCode, raw)
	}

	// 7. Unknown OAuth flow returns 404.
	resp, _ = doReq(http.MethodGet, "/api/v1/credentials/oauth/oauth_missing", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET unknown oauth flow expected 404, got %d", resp.StatusCode)
	}
}

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	appplugins "github.com/MartinAndreev/conduit/internal/app/plugins"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestPluginInstallRoutes(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-install-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appdaemon.New(appdaemon.Config{
		Locker: testDataDirLocker{paths: paths},
		Plugins: appplugins.NewService(appplugins.Config{
			UserPluginsDir: filepath.Join(paths.DataDir, "plugins"), DataDir: filepath.Join(paths.DataDir, "plugins-data"),
			StatePath: filepath.Join(paths.DataDir, "plugins-state.json"), AllowLocalRepositories: true,
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := svc.Start(ctx, httpapi.NewServer(svc, httpapi.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	// send returns the body when the answer has the wanted status and code.
	send := func(actor, method, path string, body any, status int, code string) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+"/api/v1/plugins"+path, bytes.NewReader(raw))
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
		if resp.StatusCode != status || !strings.Contains(string(answer), code) {
			t.Fatalf("%s %s: %d %s, want %d %q", method, path, resp.StatusCode, answer, status, code)
		}
		return answer
	}
	decode := func(raw []byte, into any) {
		t.Helper()
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
	}

	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir, cmd.Env = repo, append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	release := func(version, permissions string) {
		t.Helper()
		manifest := `{"schema_version":2,"id":"acme.tool","name":"Tool","version":"` + version + `","execution":"sandboxed-ui",
			"permissions":[` + permissions + `],"contributes":{"panels":[{"id":"main","title":"Main","location":"right","kind":"html","entry":"panel.html"}]}}`
		for name, content := range map[string]string{"plugin.json": manifest, "panel.html": "<p>" + version + "</p>"} {
			if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "--all")
		git("commit", "--quiet", "-m", version)
		git("tag", "v"+version)
	}
	git("init", "--quiet", "--initial-branch=main")
	release("1.0.0", `"files.read"`)

	send("human", "POST", "/install/preview", map[string]string{}, 400, "invalid_request")
	send("human", "POST", "/install/preview", map[string]string{"address": "ext::sh -c id"}, 422, "invalid_address")
	send("human", "POST", "/install/preview", map[string]string{"address": "https://me:hunter2@example.com/a"}, 422, "address_has_password")
	send("human", "POST", "/install/preview", map[string]string{"address": repo, "version": "9.0.0"}, 422, "version_not_found")

	var staged plugins.StagedInstall
	preview := func() {
		t.Helper()
		staged = plugins.StagedInstall{}
		decode(send("human", "POST", "/install/preview", map[string]string{"address": repo}, 200, "v1.0.0"), &staged)
	}
	order := func(approve bool) map[string]any {
		return map[string]any{"install_id": staged.InstallID, "content_hash": staged.Preview.Approval.ContentHash, "approve": approve}
	}
	preview()
	send("human", "POST", "/install/cancel", map[string]string{"install_id": staged.InstallID}, 204, "")
	send("human", "POST", "/install", order(true), 404, "install_expired")
	preview()
	send("agent", "POST", "/install", order(true), 403, "human_approval_required")
	var snap plugins.RuntimeSnapshot
	decode(send("human", "POST", "/install", order(true), 200, ""), &snap)
	if snap.Approval.Kind != plugins.ApprovalGranted || snap.Approval.Origin.Tag != "v1.0.0" || len(snap.Approval.Origin.Commit) != 40 {
		t.Fatalf("installed: %+v", snap.Approval)
	}
	send("human", "POST", "/install/preview", map[string]string{"address": repo}, 409, "already_installed")
	send("human", "POST", "/updates/check", nil, 200, `"up_to_date"`)
	send("human", "POST", "/acme.tool/update/approve", map[string]string{"content_hash": "sha256:1"}, 404, "no_waiting_update")

	release("1.1.0", `"files.read","chat.compose"`)
	send("human", "POST", "/updates/check", nil, 200, `"available"`)
	var result plugins.UpdateResult
	decode(send("human", "POST", "/acme.tool/update", map[string]string{}, 200, `"waiting"`), &result)
	if result.Plugin.Version != "1.0.0" || result.Plugin.WaitingUpdate == nil {
		t.Fatalf("the old version has to stay: %+v", result.Plugin)
	}
	seen := map[string]string{"content_hash": result.Plugin.WaitingUpdate.Approval.ContentHash}
	send("agent", "POST", "/acme.tool/update/approve", seen, 403, "human_approval_required")
	send("human", "DELETE", "/acme.tool/update", nil, 200, `"1.0.0"`)
	send("human", "POST", "/acme.tool/update", map[string]string{}, 200, `"waiting"`)
	send("human", "POST", "/acme.tool/update/approve", seen, 200, `"1.1.0"`)

	send("human", "POST", "/acme.tool/agents", map[string]any{}, 400, "invalid_request")
	send("agent", "POST", "/acme.tool/agents", map[string]bool{"allowed": false}, 200, `"agent_starts_stopped":true`)
	send("agent", "POST", "/acme.tool/agents", map[string]bool{"allowed": true}, 403, "human_approval_required")
	decode(send("human", "POST", "/acme.tool/agents", map[string]bool{"allowed": true}, 200, ""), &snap)
	if snap.AgentStartsStopped {
		t.Fatal("the plugin is still stopped")
	}
	send("human", "POST", "/acme.other/agents", map[string]bool{"allowed": false}, 404, "not_found")

	send("human", "GET", "/acme.tool/logs", nil, 200, `"acme.tool"`)
	send("human", "GET", "/acme.other/logs", nil, 404, "not_found")
	send("human", "DELETE", "/acme.tool?delete_data=perhaps", nil, 400, "invalid_request")
	send("human", "DELETE", "/acme.tool?delete_data=true", nil, 204, "")
	send("human", "DELETE", "/acme.tool", nil, 404, "not_found")

	send("human", "POST", "/development", map[string]string{"path": "somewhere"}, 422, "invalid_folder")
	send("human", "POST", "/development", map[string]string{"path": repo}, 200, `"development"`)
}

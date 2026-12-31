package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	appbots "github.com/MartinAndreev/conduit/internal/app/bots"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	"github.com/MartinAndreev/conduit/internal/botsinfra"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestBotProfileSettingsAndDefaultToggleHTTPAPI(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := turso.Open(ctx, filepath.Join(dataDir, "conduit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	botsSvc := appbots.Service{
		Local:   botsinfra.NewLocalStore(dataDir),
		Repo:    botsinfra.RepoLoader{},
		Trust:   store.BotTrust(),
		History: store.BotMemoryHistory(),
	}

	home, err := os.MkdirTemp(testtemp.Root(), "cnd-botprof-*")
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
		Bots:   botsSvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Shutdown(context.Background())

	doReq := func(method, path string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, info.HTTPURL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+info.AuthToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Toggle a builtin default bot off via PATCH /api/v1/bots/reviewer/enabled.
	toggleOff := doReq(http.MethodPatch, "/api/v1/bots/reviewer/enabled", map[string]any{"enabled": false})
	defer toggleOff.Body.Close()
	if toggleOff.StatusCode != http.StatusOK {
		t.Fatalf("PATCH enabled status %d", toggleOff.StatusCode)
	}
	var revBot domainbots.EffectiveBotProfile
	if err := json.NewDecoder(toggleOff.Body).Decode(&revBot); err != nil {
		t.Fatal(err)
	}
	if !revBot.IsBuiltin || revBot.Enabled {
		t.Fatalf("expected builtin reviewer disabled, got %+v", revBot)
	}

	// 2. Create custom bot "kyle" with name, avatar_image, schedule, notifications, and harness mapping.
	upsert := doReq(http.MethodPut, "/api/v1/bots/kyle", map[string]any{
		"name":               "Kyle",
		"avatar":             "KY",
		"avatar_image":       "data:image/png;base64,iVBORw0KGgo=",
		"description":        "Proactive daily workspace monitor",
		"workspace_writable": true,
		"access_policy":      "only_you",
		"harness_id":         "codex",
		"model_id":           "gpt-5.3-codex",
		"schedule": map[string]any{
			"look_around_enabled":   true,
			"look_around_interval":  "4h",
			"memory_upkeep_enabled": true,
			"memory_upkeep_cadence": "daily",
			"stale_after_days":      5,
		},
		"notifications": map[string]any{
			"mute_all":         false,
			"needs_permission": true,
			"task_complete":    true,
			"couldnt_finish":   true,
		},
	})
	defer upsert.Body.Close()
	if upsert.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/bots/kyle status %d", upsert.StatusCode)
	}
	var kyle domainbots.EffectiveBotProfile
	if err := json.NewDecoder(upsert.Body).Decode(&kyle); err != nil {
		t.Fatal(err)
	}
	if kyle.Name != "Kyle" || kyle.AvatarImage == "" || kyle.IsBuiltin || !kyle.Schedule.LookAroundEnabled || kyle.Schedule.StaleAfterDays != 5 {
		t.Fatalf("unexpected kyle profile: %+v", kyle)
	}

	// 3. Invalid access_policy fails validator/v10 with 400.
	bad := doReq(http.MethodPut, "/api/v1/bots/kyle", map[string]any{"access_policy": "invalid_scope"})
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid access_policy, got %d", bad.StatusCode)
	}

	// 4. Built-in bot handle rename is rejected (400), while custom bot handle rename succeeds.
	badRename := doReq(http.MethodPut, "/api/v1/bots/reviewer", map[string]any{"new_id": "custom-rev"})
	badRename.Body.Close()
	if badRename.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for built-in handle rename, got %d", badRename.StatusCode)
	}
	rename := doReq(http.MethodPut, "/api/v1/bots/kyle", map[string]any{"new_id": "kyle-pro", "name": "Kyle Pro"})
	defer rename.Body.Close()
	if rename.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for custom bot rename, got %d", rename.StatusCode)
	}
	var renamed domainbots.EffectiveBotProfile
	if err := json.NewDecoder(rename.Body).Decode(&renamed); err != nil {
		t.Fatal(err)
	}
	if renamed.ID != "kyle-pro" || renamed.Handle != "@kyle-pro" || renamed.Name != "Kyle Pro" {
		t.Fatalf("unexpected renamed bot: %+v", renamed)
	}

	// 5. Delete renamed custom bot kyle-pro.
	del := doReq(http.MethodDelete, "/api/v1/bots/kyle-pro", nil)
	del.Body.Close()
	if del.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/v1/bots/kyle-pro status %d", del.StatusCode)
	}
}

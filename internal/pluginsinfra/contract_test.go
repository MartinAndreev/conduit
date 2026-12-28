package pluginsinfra

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// TestHelperPluginProcess is executed as a real isolated child OS process by
// the contract & crash-recovery tests below.
func TestHelperPluginProcess(t *testing.T) {
	if os.Getenv("CONDUIT_TEST_HELPER_PLUGIN") != "1" {
		return
	}
	token := os.Getenv("CONDUIT_TEST_SECRET")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		writeResp := func(result any) {
			b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			fmt.Fprintln(os.Stdout, string(b))
		}
		switch req.Method {
		case "health.ping":
			writeResp(map[string]any{"ok": true, "has_token": token != ""})
		case "provider.info":
			writeResp(plugins.ProviderInfo{
				PluginID:     "test.dual-provider",
				ProviderName: "Test Dual Provider",
				Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM, plugins.CapabilityGitHost},
				Version:      "1.0.0",
				Healthy:      true,
			})
		case "pm.list_stories":
			writeResp(map[string]any{
				"stories": []plugins.Story{
					{ID: "st-1", Key: "CON-15", Title: "3-layer plugin platform", Status: "In Progress", StatusKind: "in_progress"},
				},
			})
		case "pm.add_comment":
			writeResp(plugins.StoryComment{
				ID:        "c-1",
				StoryID:   "st-1",
				Author:    "martin",
				Body:      "verified contract",
				CreatedAt: time.Now().UTC(),
			})
		case "git.list_prs":
			writeResp(map[string]any{
				"pull_requests": []plugins.PullRequest{
					{ID: "pr-36", Number: 36, Repo: "MartinAndreev/conduit", Title: "CON-13 browser", State: "open", CIState: "passing"},
				},
			})
		case "git.merge_pr":
			writeResp(plugins.MergeResult{Merged: true, SHA: "deadbeef", Message: "merged by human"})
		case "debug.crash_with_secret":
			// Simulate a buggy plugin that logs its secret to stderr right before crashing!
			fmt.Fprintf(os.Stderr, "fatal panic using secret %s\n", token)
			os.Exit(42)
		default:
			b, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error":   map[string]any{"code": -32601, "message": "method not found"},
			})
			fmt.Fprintln(os.Stdout, string(b))
		}
	}
	os.Exit(0)
}

func TestOutOfProcessContractsCrashRecoveryAndRedaction(t *testing.T) {
	ctx := context.Background()
	secret := "lin_api_topSecretPluginToken998877"
	crashCh := make(chan int, 2)

	manifest := plugins.Manifest{
		SchemaVersion: plugins.CurrentManifestSchemaVersion,
		ID:            "test.dual-provider",
		Name:          "Test Dual Provider",
		Version:       "1.0.0",
		Backend: &plugins.BackendLayerSpec{
			Transport:          plugins.TransportStdioJSONRPC,
			Command:            os.Args[0],
			Args:               []string{"-test.run=TestHelperPluginProcess"},
			Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM, plugins.CapabilityGitHost},
			CredentialProvider: "linear",
			CredentialEnvVar:   "CONDUIT_TEST_SECRET",
			MaxRestarts:        3,
		},
	}

	host := NewProcessHost(manifest, HostOptions{
		MayStart: func(context.Context) error { return nil },
		ExtraEnv: []string{"CONDUIT_TEST_HELPER_PLUGIN=1"},
		ResolveSecret: func(_ context.Context, provider string) (string, error) {
			if provider == "linear" {
				return secret, nil
			}
			return "", errors.New("not found")
		},
		OnCrash: func(_ string, exitCode int, _ string) {
			crashCh <- exitCode
		},
	})
	defer func() { _ = host.Stop(ctx) }()

	if err := host.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := host.HealthCheck(ctx); err != nil {
		t.Fatalf("HealthCheck: %v", err)
	}

	provider := NewRPCProvider(host)

	// 1. PMProvider contract test
	stories, err := provider.ListStories(ctx, plugins.StoryFilter{Team: "CON"})
	if err != nil || len(stories) != 1 || stories[0].Key != "CON-15" {
		t.Fatalf("PMProvider.ListStories failed: stories=%+v err=%v", stories, err)
	}
	comment, err := provider.AddComment(ctx, "st-1", "verified contract")
	if err != nil || comment.ID != "c-1" {
		t.Fatalf("PMProvider.AddComment failed: comment=%+v err=%v", comment, err)
	}

	// 2. GitHostProvider contract test + human-only Merge invariant
	prs, err := provider.ListPullRequests(ctx, plugins.PullRequestFilter{Repo: "MartinAndreev/conduit"})
	if err != nil || len(prs) != 1 || prs[0].Number != 36 {
		t.Fatalf("GitHostProvider.ListPullRequests failed: prs=%+v err=%v", prs, err)
	}
	if _, err := provider.MergePullRequest(ctx, plugins.MergePullRequestRequest{
		Repo: "MartinAndreev/conduit", Number: 36, Method: "squash", Actor: plugins.ActorBot,
	}); !errors.Is(err, plugins.ErrHumanMergeRequired) {
		t.Fatalf("expected bot merge rejected with ErrHumanMergeRequired, got %v", err)
	}
	merged, err := provider.MergePullRequest(ctx, plugins.MergePullRequestRequest{
		Repo: "MartinAndreev/conduit", Number: 36, Method: "squash", Actor: plugins.ActorHuman,
	})
	if err != nil || !merged.Merged {
		t.Fatalf("expected human merge to succeed, got %+v err=%v", merged, err)
	}

	// 3. Crash isolation + secret redaction + restart recovery
	var dummy map[string]any
	crashErr := host.Call(ctx, "debug.crash_with_secret", map[string]any{}, &dummy)
	if !errors.Is(crashErr, plugins.ErrPluginCrashed) {
		t.Fatalf("expected ErrPluginCrashed when plugin exits unexpectedly, got %v", crashErr)
	}
	if strings.Contains(crashErr.Error(), secret) {
		t.Fatalf("crash error leaked secret: %v", crashErr)
	}

	select {
	case code := <-crashCh:
		if code != 42 {
			t.Fatalf("expected crash exit code 42, got %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for plugin crash callback")
	}

	state, _, _, exitCode, lastErr, _, _, _, stderrTail := host.RuntimeStatus()
	if state != plugins.StateCrashed || exitCode == nil || *exitCode != 42 {
		t.Fatalf("expected StateCrashed with exit 42, got state=%s exit=%v", state, exitCode)
	}
	if strings.Contains(lastErr, secret) || strings.Contains(strings.Join(stderrTail, "\n"), secret) {
		t.Fatalf("plugin runtime status leaked secret! lastErr=%q stderr=%v", lastErr, stderrTail)
	}

	// 4. Recover via Restart and verify subsequent RPC succeeds
	if err := host.Restart(ctx); err != nil {
		t.Fatalf("Restart after crash failed: %v", err)
	}
	storiesAfter, err := provider.ListStories(ctx, plugins.StoryFilter{})
	if err != nil || len(storiesAfter) != 1 {
		t.Fatalf("RPC after crash recovery failed: stories=%+v err=%v", storiesAfter, err)
	}
	state, _, restarts, _, _, _, _, _, _ := host.RuntimeStatus()
	if state != plugins.StateRunning || restarts != 1 {
		t.Fatalf("expected running with restartCount=1, got state=%s restarts=%d", state, restarts)
	}
}

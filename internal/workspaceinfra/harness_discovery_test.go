package workspaceinfra

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHarnessInspectorDiscoverAndLocalUsage(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	// Fixture 1: Codex models_cache.json + rollout session token_count with rate_limits.
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexDir, "sessions", "2026", "12", "23"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "models_cache.json"), []byte(`{
		"models": [
			{"slug": "gpt-6.3-astra", "display_name": "GPT-6.3-Astra", "visibility": "list"},
			{"slug": "gpt-secret-hide", "display_name": "Hidden", "visibility": "hide"}
		]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexDir, "sessions", "2026", "12", "23", "rollout-1.jsonl"), []byte(
		`{"timestamp":"2026-12-23T11:30:00Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":12000,"cached_input_tokens":4000,"output_tokens":500}},"rate_limits":{"plan_type":"prolite","primary":{"used_percent":4.0,"window_minutes":300,"resets_at":1798045200},"secondary":{"used_percent":18.5,"window_minutes":10080,"resets_at":1798322057},"credits":{"has_credits":true,"balance":"142.50"}}}}`+"\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}

	// Fixture 2: Claude settings.json + local project session jsonl usage.
	claudeProj := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(claudeProj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"claude-opus-5-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeProj, "sess-1.jsonl"), []byte(
		`{"timestamp":"2026-12-23T11:45:00Z","message":{"model":"claude-opus-5-5","usage":{"input_tokens":5000,"output_tokens":900,"cache_read_input_tokens":10000,"cache_creation_input_tokens":1000}}}`+"\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}

	insp := &HarnessInspector{
		HomeDir: func() (string, error) { return home, nil },
		Now:     func() time.Time { return now },
	}

	catalog, err := insp.DiscoverHarnesses(context.Background())
	if err != nil {
		t.Fatalf("DiscoverHarnesses: %v", err)
	}
	if len(catalog) != 4 {
		t.Fatalf("expected 4 harnesses, got %d", len(catalog))
	}

	var foundCodex, foundClaude bool
	for _, item := range catalog {
		if item.ID == "codex" {
			foundCodex = true
			if !item.SupportsReadOnly {
				t.Fatal("expected codex SupportsReadOnly=true")
			}
			if len(item.Models) != 1 || item.Models[0].ID != "gpt-6.3-astra" {
				t.Fatalf("unexpected codex models: %+v", item.Models)
			}
		}
		if item.ID == "claude" {
			foundClaude = true
			if len(item.Models) == 0 || item.Models[0].ID != "claude-opus-5-5" {
				t.Fatalf("expected configured claude model first, got %+v", item.Models)
			}
		}
	}
	if !foundCodex || !foundClaude {
		t.Fatalf("missing expected harness entries: codex=%v claude=%v", foundCodex, foundClaude)
	}

	usage, err := insp.ReadLocalHarnessUsage(context.Background(), now.Add(-24*time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatalf("ReadLocalHarnessUsage: %v", err)
	}
	if len(usage) < 2 {
		t.Fatalf("expected at least 2 local harness usage summaries, got %+v", usage)
	}
	var gotCodex, gotClaude bool
	for _, u := range usage {
		if u.HarnessID == "codex" {
			gotCodex = true
			if u.InputTokens != 12000 || u.OutputTokens != 500 || u.UsedPercent == nil || *u.UsedPercent != 18.5 {
				t.Fatalf("unexpected codex usage: %+v", u)
			}
			if u.PlanType != "prolite" || u.CreditsBalance == nil || *u.CreditsBalance != 142.5 {
				t.Fatalf("unexpected codex plan/credits: %+v", u)
			}
			if u.PrimaryResetsAt == nil || len(u.Windows) != 2 {
				t.Fatalf("expected codex PrimaryResetsAt and 2 windows (5h + Weekly), got %+v", u)
			}
		}
		if u.HarnessID == "claude" {
			gotClaude = true
			if u.InputTokens != 5000 || u.OutputTokens != 900 || u.CacheReadTokens != 10000 {
				t.Fatalf("unexpected claude usage: %+v", u)
			}
			if len(u.Windows) != 2 || u.Windows[0].ID != "5h" || u.Windows[1].ID != "weekly" {
				t.Fatalf("expected claude 5h+weekly windows, got %+v", u.Windows)
			}
		}
	}
	if !gotCodex || !gotClaude {
		t.Fatalf("missing usage entries: codex=%v claude=%v", gotCodex, gotClaude)
	}
}

func TestParseAntigravityUsageJSON(t *testing.T) {
	raw := []byte(`{
		"status": "SUCCESS",
		"command": {
			"name": "usage",
			"data": {
				"groups": [
					{
						"name": "Gemini Models",
						"buckets": [
							{"id": "gemini-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 0.72, "reset_time": "2026-12-29T15:28:30Z"},
							{"id": "gemini-5h", "name": "Five Hour Limit Remaining", "window": "5h", "remaining_fraction": 0.96, "reset_time": "2026-12-24T19:15:02Z"}
						]
					},
					{
						"name": "Claude and GPT models",
						"buckets": [
							{"id": "3p-weekly", "name": "Weekly Limit Remaining", "window": "weekly", "remaining_fraction": 1}
						]
					}
				]
			}
		}
	}`)
	now := time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	summary, ok := ParseAntigravityUsageJSON(raw, now)
	if !ok {
		t.Fatal("expected ParseAntigravityUsageJSON to succeed")
	}
	if summary.HarnessID != "antigravity" || summary.PlanType != "Gemini" {
		t.Fatalf("unexpected summary header: %+v", summary)
	}
	if summary.UsedPercent == nil || *summary.UsedPercent < 27.9 || *summary.UsedPercent > 28.1 {
		t.Fatalf("expected ~28%% used, got %v", summary.UsedPercent)
	}
	if summary.PrimaryResetsAt == nil || summary.PrimaryResetsAt.Format(time.RFC3339) != "2026-12-29T15:28:30Z" {
		t.Fatalf("unexpected reset time: %v", summary.PrimaryResetsAt)
	}
	if len(summary.Windows) != 3 {
		t.Fatalf("expected 3 buckets, got %d", len(summary.Windows))
	}
}

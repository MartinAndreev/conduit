package workspaceinfra

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
)

func TestParseClaudeUsageJSON(t *testing.T) {
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	raw := []byte(`{
		"five_hour": { "utilization": 19.0, "resets_at": "2026-12-24T19:12:00Z" },
		"seven_day": { "utilization": 41.0, "resets_at": "2026-12-26T07:25:00Z" },
		"limits": [
			{
				"kind": "weekly_scoped",
				"percent": 2.0,
				"resets_at": "2026-12-26T07:25:00Z",
				"scope": { "model": { "display_name": "Fable" } }
			}
		],
		"extra_usage": {
			"is_enabled": true,
			"used_credits": 1083,
			"monthly_limit": 1000,
			"decimal_places": 2,
			"currency": "USD",
			"utilization": 100.0
		}
	}`)

	summary, ok := ParseClaudeUsageJSON(raw, now)
	if !ok {
		t.Fatalf("expected ParseClaudeUsageJSON to succeed")
	}
	if summary.UsedPercent == nil || *summary.UsedPercent != 41.0 {
		t.Fatalf("expected headline weekly percent 41.0, got %v", summary.UsedPercent)
	}
	if len(summary.Windows) != 3 {
		t.Fatalf("expected 3 windows (5h, Weekly, Fable), got %d", len(summary.Windows))
	}
	if summary.Windows[0].Label != "5h" || *summary.Windows[0].UsedPercent != 19.0 {
		t.Fatalf("unexpected 5h window: %+v", summary.Windows[0])
	}
	if summary.Windows[1].Label != "Weekly" || *summary.Windows[1].UsedPercent != 41.0 {
		t.Fatalf("unexpected Weekly window: %+v", summary.Windows[1])
	}
	if summary.Windows[2].Label != "Fable" || *summary.Windows[2].UsedPercent != 2.0 {
		t.Fatalf("unexpected Fable window: %+v", summary.Windows[2])
	}
	if summary.ExtraUsage == nil || !summary.ExtraUsage.Enabled {
		t.Fatalf("expected ExtraUsage to be populated")
	}
	if summary.ExtraUsage.Spent != 10.83 {
		t.Fatalf("expected spent 10.83, got %v", summary.ExtraUsage.Spent)
	}
	if summary.ExtraUsage.SpendLimit == nil || *summary.ExtraUsage.SpendLimit != 10.00 {
		t.Fatalf("expected spend limit 10.00, got %v", summary.ExtraUsage.SpendLimit)
	}
	if summary.ExtraUsage.UsedPercent == nil || *summary.ExtraUsage.UsedPercent != 100.0 {
		t.Fatalf("expected clamped extra usage percent 100.0, got %v", summary.ExtraUsage.UsedPercent)
	}
}

func TestParseOpenCodeGoUsageJSON(t *testing.T) {
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	raw := []byte(`{
		"usage": {
			"rolling": { "percent": 0, "resetsAt": "2026-12-24T23:24:00Z" },
			"weekly":  { "percent": 1, "resetsAt": "2026-12-27T23:25:00Z" },
			"monthly": { "percent": 11, "resetsAt": "2026-12-26T15:25:00Z" }
		}
	}`)

	summary, ok := ParseOpenCodeGoUsageJSON(raw, now)
	if !ok {
		t.Fatalf("expected ParseOpenCodeGoUsageJSON to succeed")
	}
	if summary.PlanType != "Go" {
		t.Fatalf("expected PlanType Go, got %q", summary.PlanType)
	}
	if summary.UsedPercent == nil || *summary.UsedPercent != 11.0 {
		t.Fatalf("expected headline monthly percent 11, got %v", summary.UsedPercent)
	}
	if len(summary.Windows) != 3 {
		t.Fatalf("expected 3 windows (5h, Weekly, Monthly), got %d", len(summary.Windows))
	}
	if summary.Windows[0].Label != "5h" || summary.Windows[1].Label != "Weekly" || summary.Windows[2].Label != "Monthly" {
		t.Fatalf("unexpected window labels: %+v", summary.Windows)
	}
}

func TestLiveUsageFetchersCacheAndInvalidate(t *testing.T) {
	var claudeHits, ocHits atomic.Int32
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)

	claudeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claudeHits.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-claude-tok" {
			t.Errorf("unexpected claude auth header: %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("anthropic-beta") != claudeOAuthBetaHeader {
			t.Errorf("missing anthropic-beta header: %q", r.Header.Get("anthropic-beta"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"five_hour":{"utilization":19,"resets_at":"2026-12-24T19:12:00Z"},"seven_day":{"utilization":41,"resets_at":"2026-12-26T07:25:00Z"}}`))
	}))
	defer claudeSrv.Close()

	ocSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ocHits.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-oc-key" {
			t.Errorf("unexpected opencode auth header: %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("x-opencode-org-id") != "org_test123" {
			t.Errorf("unexpected org header: %q", r.Header.Get("x-opencode-org-id"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"usage":{"rolling":{"percent":0,"resetsAt":"2026-12-24T23:24:00Z"},"weekly":{"percent":1,"resetsAt":"2026-12-27T23:25:00Z"},"monthly":{"percent":11,"resetsAt":"2026-12-26T15:25:00Z"}}}`))
	}))
	defer ocSrv.Close()

	inspector := &HarnessInspector{
		HomeDir:            func() (string, error) { return t.TempDir(), nil },
		Now:                func() time.Time { return now },
		HTTPClient:         claudeSrv.Client(),
		ClaudeUsageURL:     claudeSrv.URL,
		OpenCodeGoUsageURL: ocSrv.URL,
		ClaudeTokenLookup: func(context.Context) (string, string, bool) {
			return "test-claude-tok", "max", true
		},
		OpenCodeKeyLookup: func(context.Context) (string, string, bool) {
			return "test-oc-key", "org_test123", true
		},
	}

	ctx := context.Background()
	cs, problem := inspector.fetchClaudeLiveUsage(ctx, t.TempDir(), now)
	if problem != "" || cs.UsedPercent == nil || *cs.UsedPercent != 41 || cs.PlanType != "max" {
		t.Fatalf("unexpected claude live usage: problem=%q summary=%+v", problem, cs)
	}
	os, ok := inspector.fetchOpenCodeGoLiveUsage(ctx, t.TempDir(), now)
	if !ok || os.UsedPercent == nil || *os.UsedPercent != 11 {
		t.Fatalf("unexpected opencode live usage: ok=%v summary=%+v", ok, os)
	}

	// Second call within TTL must hit cache.
	_, _ = inspector.fetchClaudeLiveUsage(ctx, t.TempDir(), now.Add(10*time.Second))
	_, _ = inspector.fetchOpenCodeGoLiveUsage(ctx, t.TempDir(), now.Add(10*time.Second))
	if claudeHits.Load() != 1 || ocHits.Load() != 1 {
		t.Fatalf("expected 1 cached hit each, got claude=%d oc=%d", claudeHits.Load(), ocHits.Load())
	}

	// Explicit cache invalidation forces fresh HTTP fetch.
	inspector.InvalidateUsageCache()
	_, _ = inspector.fetchClaudeLiveUsage(ctx, t.TempDir(), now.Add(11*time.Second))
	_, _ = inspector.fetchOpenCodeGoLiveUsage(ctx, t.TempDir(), now.Add(11*time.Second))
	if claudeHits.Load() != 2 || ocHits.Load() != 2 {
		t.Fatalf("expected 2 hits each after invalidation, got claude=%d oc=%d", claudeHits.Load(), ocHits.Load())
	}
}

func TestClaudeUsageSaysWhyThereAreNoPercentages(t *testing.T) {
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer server.Close()
	home := t.TempDir()
	inspector := &HarnessInspector{
		HomeDir: func() (string, error) { return home, nil }, Now: func() time.Time { return now },
		HTTPClient: server.Client(), ClaudeUsageURL: server.URL,
	}
	// As the installer of Claude Code leaves it, with or without the folder in PATH.
	program := filepath.Join(home, ".local", "bin", "claude")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	t.Setenv("PATH", "")
	putFile(t, program, "")

	expect := func(want queries.LiveUsageProblem) {
		t.Helper()
		all, err := inspector.ReadLocalHarnessUsage(t.Context(), now.Add(-24*time.Hour), now)
		if err != nil || len(all) == 0 || all[0].HarnessID != "claude" || !all[0].Installed || all[0].LiveProblem != want {
			t.Fatalf("want %q: %+v %v", want, all, err)
		}
	}
	expect(queries.LiveUsageSignedOut)
	putFile(t, filepath.Join(home, ".claude", ".credentials.json"), `{"claudeAiOauth":{"accessToken":"test","subscriptionType":"max"}}`)
	status = http.StatusUnauthorized
	expect(queries.LiveUsageExpired)
	status = http.StatusInternalServerError
	expect(queries.LiveUsageUnavailable)
}

func putFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeCredentialServerGuardAndKeyFallback(t *testing.T) {
	// Self-hosted server key must be rejected so private keys never leak to opencode.ai.
	if _, _, ok := ParseOpenCodeCredentialValue([]byte(`{"type":"key","key":"secret-selfhosted","metadata":{"server":"https://internal.corp/console"}}`)); ok {
		t.Fatalf("expected self-hosted OpenCode credential to be rejected")
	}
	// Official opencode.ai/console server key is accepted.
	if k, _, ok := ParseOpenCodeCredentialValue([]byte(`{"type":"key","key":"ok-console","metadata":{"server":"https://opencode.ai/console/"}}`)); !ok || k != "ok-console" {
		t.Fatalf("expected official console key to be accepted, got ok=%v key=%q", ok, k)
	}

	// Multi-key fallback: first key returns 401, second returns 403, third succeeds 200.
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer stale-key":
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer zen-only-key":
			w.WriteHeader(http.StatusForbidden)
		case "Bearer valid-go-key":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"usage":{"rolling":{"percent":2,"resetsAt":"2026-12-24T23:24:00Z"},"weekly":{"percent":5,"resetsAt":"2026-12-27T23:25:00Z"},"monthly":{"percent":12,"resetsAt":"2026-12-26T15:25:00Z"}}}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	inspector := &HarnessInspector{
		HomeDir:            func() (string, error) { return t.TempDir(), nil },
		Now:                func() time.Time { return now },
		HTTPClient:         srv.Client(),
		OpenCodeGoUsageURL: srv.URL,
		OpenCodeKeysLookup: func(context.Context) []openCodeGoCredential {
			return []openCodeGoCredential{
				{Key: "stale-key"},
				{Key: "zen-only-key"},
				{Key: "valid-go-key"},
			}
		},
	}

	summary, ok := inspector.fetchOpenCodeGoLiveUsage(context.Background(), t.TempDir(), now)
	if !ok || summary.UsedPercent == nil || *summary.UsedPercent != 12 {
		t.Fatalf("expected fallback to valid-go-key (12%%), got ok=%v summary=%+v", ok, summary)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 HTTP attempts across candidate keys, got %d", calls.Load())
	}
}

func TestAntigravityIgnoresEpochZeroResetTime(t *testing.T) {
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	raw := []byte(`{
		"status": "SUCCESS",
		"command": {
			"name": "usage",
			"data": {
				"groups": [
					{
						"name": "Claude and GPT Models",
						"buckets": [
							{ "id": "3p-5h", "window": "5h", "remaining_fraction": 1.0, "reset_time": "1970-01-01T00:00:00Z" }
						]
					}
				]
			}
		}
	}`)
	summary, ok := ParseAntigravityUsageJSON(raw, now)
	if !ok || len(summary.Windows) != 1 {
		t.Fatalf("expected 1 bucket, got ok=%v windows=%+v", ok, summary.Windows)
	}
	if summary.Windows[0].ResetsAt != nil {
		t.Fatalf("expected epoch-0 reset_time to be ignored (nil), got %v", summary.Windows[0].ResetsAt)
	}
}

func TestReadClaudeLocalUsageDeduplicatesContentBlocksAndSkipsSynthetic(t *testing.T) {
	tmpHome := t.TempDir()
	projDir := filepath.Join(tmpHome, ".claude", "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	ts := now.Add(-10 * time.Minute).Format(time.RFC3339Nano)
	lines := `{"timestamp":"` + ts + `","requestId":"req_1","message":{"id":"msg_1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":500,"cache_creation_input_tokens":20}}}` + "\n" +
		`{"timestamp":"` + ts + `","requestId":"req_1","message":{"id":"msg_1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"output_tokens":180,"cache_read_input_tokens":500,"cache_creation_input_tokens":20}}}` + "\n" +
		`{"timestamp":"` + ts + `","requestId":"req_2","message":{"id":"msg_2","model":"<synthetic>","usage":{"input_tokens":999,"output_tokens":999}}}` + "\n"
	if err := os.WriteFile(filepath.Join(projDir, "session.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatalf("write jsonl: %v", err)
	}

	summary, ok := readClaudeLocalUsage(context.Background(), tmpHome, now, now.Add(-24*time.Hour), now.Add(time.Minute), true)
	if !ok {
		t.Fatalf("expected claude local usage to succeed")
	}
	if summary.EventCount != 1 {
		t.Fatalf("expected 1 deduplicated event (excluding synthetic), got %d", summary.EventCount)
	}
	if summary.InputTokens != 100 || summary.OutputTokens != 180 {
		t.Fatalf("expected max-deduped tokens (in=100, out=180), got in=%d out=%d", summary.InputTokens, summary.OutputTokens)
	}
}

func TestParseCodexRateLimitsRPCResult(t *testing.T) {
	now := time.Date(2026, 12, 24, 18, 25, 0, 0, time.UTC)
	raw := []byte(`{
		"rateLimits": {
			"limitId": "codex",
			"planType": "prolite",
			"primary": { "usedPercent": 14, "windowDurationMins": 300, "resetsAt": 1798140000 },
			"secondary": { "usedPercent": 40, "windowDurationMins": 10080, "resetsAt": 1798316400 },
			"credits": { "hasCredits": true, "balance": "217.11" }
		}
	}`)
	summary, ok := ParseCodexRateLimitsRPCResult(raw, now)
	if !ok {
		t.Fatalf("expected ParseCodexRateLimitsRPCResult to succeed")
	}
	if summary.PlanType != "prolite" {
		t.Fatalf("expected planType prolite, got %q", summary.PlanType)
	}
	if summary.UsedPercent == nil || *summary.UsedPercent != 40 {
		t.Fatalf("expected weekly headline percent 40, got %v", summary.UsedPercent)
	}
	if summary.CreditsBalance == nil || *summary.CreditsBalance != 217.11 {
		t.Fatalf("expected credits 217.11, got %v", summary.CreditsBalance)
	}
	if len(summary.Windows) != 2 || summary.Windows[0].Label != "5h" || summary.Windows[1].Label != "Weekly" {
		t.Fatalf("unexpected codex windows: %+v", summary.Windows)
	}
}

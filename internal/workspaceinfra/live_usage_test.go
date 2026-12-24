package workspaceinfra

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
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
	cs, ok := inspector.fetchClaudeLiveUsage(ctx, t.TempDir(), now)
	if !ok || cs.UsedPercent == nil || *cs.UsedPercent != 41 || cs.PlanType != "max" {
		t.Fatalf("unexpected claude live usage: ok=%v summary=%+v", ok, cs)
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

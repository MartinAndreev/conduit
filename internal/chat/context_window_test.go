package chat

import (
	"testing"

	"github.com/MartinAndreev/conduit/internal/configuration"
)

func TestModelContextLimitTokens(t *testing.T) {
	cases := []struct {
		harness configuration.HarnessID
		model   string
		want    int64
	}{
		{configuration.Antigravity, "gemini-3-pro", 1_000_000},
		{configuration.Claude, "claude-opus-5-6", 1_000_000},
		{configuration.Claude, "claude-opus-4-6", 1_000_000},
		{configuration.Claude, "claude-haiku-4-5", 200_000},
		{configuration.Codex, "gpt-6.2-sol", 500_000},
		{configuration.Codex, "gpt-6.3-astra", 272_000},
		{configuration.Codex, "gpt-5.4", 400_000},
		{configuration.Codex, "gpt-5.1-codex-mini", 272_000},
	}
	for _, tc := range cases {
		if got := ModelContextLimitTokens(tc.harness, tc.model); got != tc.want {
			t.Errorf("ModelContextLimitTokens(%q, %q) = %d, want %d", tc.harness, tc.model, got, tc.want)
		}
	}
}

func TestComputeContextOccupancyTokens(t *testing.T) {
	// Claude excludes cache reads/writes from InputTokens, so sum all parts.
	claudeTotal := ComputeContextOccupancyTokens(configuration.Claude, TurnTokenUsage{
		InputTokens:      1200,
		CacheReadTokens:  45_000,
		CacheWriteTokens: 3_000,
		OutputTokens:     800,
	})
	if claudeTotal != 50_000 {
		t.Fatalf("claude occupancy = %d, want 50000", claudeTotal)
	}

	// Codex / Gemini include cache reads inside InputTokens, so do not double-count.
	geminiTotal := ComputeContextOccupancyTokens(configuration.Antigravity, TurnTokenUsage{
		InputTokens:     200_000,
		CacheReadTokens: 150_000,
		OutputTokens:    5_300,
	})
	if geminiTotal != 205_300 {
		t.Fatalf("gemini occupancy = %d, want 205300", geminiTotal)
	}
}

func TestComputeContextUsagePercent(t *testing.T) {
	if got := ComputeContextUsagePercent(205_300, 1_000_000); got != 20.5 {
		t.Fatalf("pct = %v, want 20.5", got)
	}
	if got := ComputeContextUsagePercent(300_000, 200_000); got != 100 {
		t.Fatalf("clamped pct = %v, want 100", got)
	}
}

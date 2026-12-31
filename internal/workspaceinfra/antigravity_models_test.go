package workspaceinfra

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/app/workspace/queries"
)

// Recorded from agy 1.6.7 on 2026-12-31, shortened.
const recordedAntigravityModels = `Fetching available models...
gemini-4-neon-high	Gemini Neon (High)
gemini-4-neon-xhigh	Gemini Neon (XHigh)
gemini-4-neon-medium	Gemini Neon (Medium)
gemini-4-neon-low	Gemini Neon (Low)
gemini-4-carbon-medium	Gemini Carbon (Medium)
gemini-4-carbon-high	Gemini Carbon (High)
gemini-4-carbon-low	Gemini Carbon (Low)
gemini-pro-orchestrator	Orchestrator (Carbon)
claude-opus-5-5-low	Claude Opus 5.5 (Low)
claude-opus-5-5-medium	Claude Opus 5.5 (Medium)
claude-opus-5-5-high	Claude Opus 5.5 (High)
`

func TestParseAntigravityModels(t *testing.T) {
	models := ParseAntigravityModels([]byte(strings.ReplaceAll(recordedAntigravityModels, "\n", "\r\n")))
	want := []struct {
		id, label string
		efforts   []string
	}{
		{"gemini-4-neon", "Gemini Neon", []string{"low", "medium", "high", "xhigh"}},
		{"gemini-4-carbon", "Gemini Carbon", []string{"low", "medium", "high"}},
		{"gemini-pro-orchestrator", "Orchestrator (Carbon)", []string{}},
		{"claude-opus-5-5", "Claude Opus 5.5", []string{"low", "medium", "high"}},
	}
	if len(models) != len(want) {
		t.Fatalf("models = %+v", models)
	}
	for i, w := range want {
		m := models[i]
		if m.ID != w.id || m.Label != w.label || !slices.Equal(m.EffortLevels, w.efforts) {
			t.Errorf("model %d = %+v, want %+v", i, m, w)
		}
		if m.ProviderID != "" {
			t.Errorf("%s has provider %q; Antigravity has no provider choice", m.ID, m.ProviderID)
		}
	}
	// The window tells "no choice of effort" from "unknown" by the empty list.
	encoded, err := json.Marshal(models[2])
	if err != nil || !strings.Contains(string(encoded), `"effort_levels":[]`) {
		t.Fatalf("orchestrator = %s, %v", encoded, err)
	}
}

func TestAntigravityModelsAreKeptWhenTheCLIFails(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	calls := 0
	var failure error
	insp := &HarnessInspector{
		Now: func() time.Time { return now },
		AntigravityModels: func(context.Context, string) ([]byte, error) {
			calls++
			return []byte(recordedAntigravityModels), failure
		},
	}
	discover := func() []queries.HarnessModelOption {
		return insp.discoverAntigravity(context.Background(), t.TempDir()).Models
	}
	if got := discover(); len(got) != 4 || got[0].ID != "gemini-4-neon" {
		t.Fatalf("models = %+v", got)
	}
	discover()
	if calls != 1 {
		t.Fatalf("agy was asked %d times within the cache time", calls)
	}
	now = now.Add(antigravityModelsTTL + time.Second)
	failure = errors.New("offline")
	if got := discover(); len(got) != 4 || calls != 2 {
		t.Fatalf("after a failure: calls = %d, models = %+v", calls, got)
	}

	offline := &HarnessInspector{AntigravityModels: insp.AntigravityModels}
	if got := offline.discoverAntigravity(context.Background(), t.TempDir()).Models; len(got) == 0 || got[0].ID != "gemini-4-neon" {
		t.Fatalf("fallback = %+v", got)
	}
}

package workspaceinfra

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestOpenCodeModelsWithoutItsBackgroundService(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	var asked [][]string
	var failure error
	insp := &HarnessInspector{
		Now: func() time.Time { return now },
		OpenCodeModels: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			asked = append(asked, args)
			return []byte("openai/gpt-6\nopenai/gpt-6\nopenrouter/z-ai/glm-5\n# note\nplain words\nword\n"), failure
		},
	}
	discover := func() []string {
		var ids []string
		for _, model := range insp.discoverOpenCode(context.Background(), t.TempDir()).Models {
			ids = append(ids, model.ProviderID+"|"+model.ID)
		}
		return ids
	}
	want := []string{"openai|openai/gpt-6", "openrouter|openrouter/z-ai/glm-5"}
	if got := discover(); !slices.Equal(got, want) {
		t.Fatalf("models = %q", got)
	}
	discover()
	if len(asked) != 1 || !slices.Contains(asked[0], "--standalone") {
		t.Fatalf("asked = %q", asked)
	}
	now = now.Add(openCodeModelsTTL + time.Second)
	failure = errors.New("port already in use")
	if got := discover(); !slices.Equal(got, want) || len(asked) != 3 {
		t.Fatalf("after a failure: asked = %q, models = %q", asked, got)
	}
}

func TestOlderOpenCodeIsAskedWithoutTheUnknownFlag(t *testing.T) {
	insp := &HarnessInspector{OpenCodeModels: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "--standalone") {
			return nil, errors.New("unrecognized flag")
		}
		return []byte("openai/gpt-6\n"), nil
	}}
	if got := insp.discoverOpenCode(context.Background(), t.TempDir()).Models; len(got) != 1 || got[0].ID != "openai/gpt-6" {
		t.Fatalf("models = %+v", got)
	}
}

func TestOpenCodeModelsAreNeverInvented(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	working := false
	insp := &HarnessInspector{
		HomeDir:           func() (string, error) { return t.TempDir(), nil },
		Now:               func() time.Time { return now },
		AntigravityModels: func(context.Context, string) ([]byte, error) { return nil, errors.New("offline") },
		OpenCodeModels: func(context.Context, string, ...string) ([]byte, error) {
			if !working {
				return nil, errors.New("cannot start")
			}
			return []byte("openai/gpt-6\n"), nil
		},
	}
	discover := func() int {
		items, err := insp.DiscoverHarnesses(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.ID == "opencode" {
				if item.Models == nil {
					t.Fatal("the list must be empty, not null")
				}
				return len(item.Models)
			}
		}
		t.Fatal("opencode is missing")
		return 0
	}
	if got := discover(); got != 0 {
		t.Fatalf("%d invented models", got)
	}
	// The failure is not held as long as a good answer.
	working = true
	now = now.Add(emptyCatalogTTL + time.Second)
	if got := discover(); got != 1 {
		t.Fatalf("%d models after OpenCode recovered", got)
	}
}

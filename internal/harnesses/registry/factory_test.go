package registry

import (
	"errors"
	"testing"

	"github.com/MartinAndreev/conduit/internal/configuration"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestFactoryCoversAllSupportedHarnesses(t *testing.T) {
	supported := configuration.Supported()
	if len(descriptors) != len(supported) {
		t.Fatalf("descriptor count = %d, want %d (%v)", len(descriptors), len(supported), supported)
	}
	factory := Factory{}
	for _, id := range supported {
		p, err := factory.Resolve(id, configuration.Config{})
		if err != nil {
			t.Fatalf("Resolve(%q) error = %v", id, err)
		}
		if p == nil {
			t.Fatalf("Resolve(%q) returned nil provider", id)
		}
	}
}

func TestFactoryReadOnlyEnforcedFailClosed(t *testing.T) {
	roFactory := Factory{Options: Options{ReadOnly: true, Variant: "high"}}
	for _, id := range []configuration.HarnessID{configuration.Codex, configuration.Claude, configuration.OpenCode, configuration.Antigravity} {
		if p, err := roFactory.Resolve(id, configuration.Config{}); err != nil || p == nil {
			t.Fatalf("Resolve(%q, read-only) = (%v, %v), want provider", id, p, err)
		}
	}
	if p, err := roFactory.Resolve(configuration.FX, configuration.Config{}); !errors.Is(err, ErrReadOnlyUnsupported) || p != nil {
		t.Fatalf("Resolve(fx, read-only) = (%v, %v), want ErrReadOnlyUnsupported", p, err)
	}
}

func TestFactoryRejectsUnknownHarnessID(t *testing.T) {
	factory := Factory{}
	for _, unknown := range []configuration.HarnessID{"", "cursor", "grok", "CODEX"} {
		p, err := factory.Resolve(unknown, configuration.Config{})
		if !errors.Is(err, ErrUnsupportedHarness) || p != nil {
			t.Fatalf("Resolve(%q) = (%v, %v), want ErrUnsupportedHarness", unknown, p, err)
		}
	}
}

func TestConfiguredExecutablePreference(t *testing.T) {
	cfg := configuration.Config{
		Harnesses: map[configuration.HarnessID]configuration.Harness{
			configuration.Codex: {
				Executable: "/custom/codex",
				InitialDiscovery: &configuration.Observation{
					Kind: configuration.Found,
					Path: "/discovered/codex",
				},
			},
			configuration.Antigravity: {
				InitialDiscovery: &configuration.Observation{
					Kind: configuration.Found,
					Path: "/usr/local/bin/agy",
				},
			},
			configuration.Claude: {
				InitialDiscovery: &configuration.Observation{
					Kind: configuration.Missing,
					Path: "/ignored/claude",
				},
			},
		},
	}
	if got := configuredExecutable(cfg, configuration.Codex); got != "/custom/codex" {
		t.Fatalf("Codex executable = %q, want /custom/codex", got)
	}
	if got := configuredExecutable(cfg, configuration.Antigravity); got != "/usr/local/bin/agy" {
		t.Fatalf("Antigravity executable = %q, want /usr/local/bin/agy", got)
	}
	if got := configuredExecutable(cfg, configuration.Claude); got != "" {
		t.Fatalf("Claude executable = %q, want empty for missing discovery", got)
	}
	if got := configuredExecutable(cfg, configuration.OpenCode); got != "" {
		t.Fatalf("OpenCode executable = %q, want empty", got)
	}
}

func TestPermissionModeAsksOnlyWhereTheAdapterCanAnswer(t *testing.T) {
	want := map[configuration.HarnessID]provider.PermissionMode{
		configuration.Antigravity: provider.PermissionAsk,
		configuration.FX:          provider.PermissionAsk,
		configuration.Claude:      provider.PermissionDeny,
		configuration.Codex:       provider.PermissionDeny,
		configuration.OpenCode:    provider.PermissionDeny,
	}
	for _, id := range configuration.Supported() {
		if got := PermissionMode(id, provider.PermissionAsk); got != want[id] {
			t.Errorf("%s: %q, want %q", id, got, want[id])
		}
		if got := PermissionMode(id, provider.PermissionDeny); got != provider.PermissionDeny {
			t.Errorf("%s: deny became %q", id, got)
		}
	}
}

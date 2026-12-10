package registry

import (
	"errors"
	"testing"

	"github.com/MartinAndreev/conduit/internal/configuration"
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
	if p, err := roFactory.Resolve(configuration.Codex, configuration.Config{}); err != nil || p == nil {
		t.Fatalf("Resolve(codex, read-only) = (%v, %v), want provider", p, err)
	}
	for _, id := range []configuration.HarnessID{configuration.OpenCode, configuration.Claude, configuration.FX, configuration.Antigravity} {
		p, err := roFactory.Resolve(id, configuration.Config{})
		if !errors.Is(err, ErrReadOnlyUnsupported) || p != nil {
			t.Fatalf("Resolve(%q, read-only) = (%v, %v), want ErrReadOnlyUnsupported", id, p, err)
		}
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

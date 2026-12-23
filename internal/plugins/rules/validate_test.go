package rules

import (
	"errors"
	"testing"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

func TestValidateManifest3Layers(t *testing.T) {
	valid := plugins.Manifest{
		SchemaVersion: 1,
		ID:            "conduit.linear",
		Name:          "Linear",
		Version:       "1.0.0",
		Backend: &plugins.BackendLayerSpec{
			Transport:          plugins.TransportStdioJSONRPC,
			Command:            "conduit-plugin-linear",
			Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
			CredentialProvider: "linear",
			CredentialEnvVar:   "LINEAR_API_KEY",
			MaxRestarts:        3,
		},
		UI: &plugins.UILayerSpec{
			Slots: []plugins.UISlot{plugins.UISlotStoryViewer, plugins.UISlotKanbanCard},
			SandboxedPanels: []plugins.SandboxedPanelSpec{
				{ID: "cycle-view", Title: "Cycle View", Entry: "panels/cycle.html", CSP: "default-src 'self'"},
			},
		},
		Editor: &plugins.EditorLayerSpec{
			LSPProfiles: []plugins.LSPProfileSpec{
				{LanguageID: "markdown", Command: "marksman", Extensions: []string{".md"}},
			},
		},
	}
	if err := ValidateManifest(valid); err != nil {
		t.Fatalf("expected valid 3-layer manifest, got %v", err)
	}
	layers := SummarizeLayers(valid)
	if !layers.Backend || !layers.UI || !layers.Editor {
		t.Fatalf("expected all 3 layers active, got %+v", layers)
	}
}

func TestValidateManifestRejectsUnsafeSecretsAndPaths(t *testing.T) {
	cases := []struct {
		name     string
		manifest plugins.Manifest
	}{
		{
			name: "passthrough secret env var",
			manifest: plugins.Manifest{
				SchemaVersion: 1, ID: "bad.env", Name: "Bad", Version: "1.0.0",
				Backend: &plugins.BackendLayerSpec{
					Transport:      plugins.TransportStdioJSONRPC,
					Command:        "plugin",
					EnvPassthrough: []string{"GITHUB_TOKEN"},
				},
			},
		},
		{
			name: "sandboxed panel traversal",
			manifest: plugins.Manifest{
				SchemaVersion: 1, ID: "bad.panel", Name: "Bad", Version: "1.0.0",
				UI: &plugins.UILayerSpec{
					SandboxedPanels: []plugins.SandboxedPanelSpec{
						{ID: "p1", Title: "P1", Entry: "../../etc/passwd"},
					},
				},
			},
		},
		{
			name: "sandboxed panel unsafe-eval",
			manifest: plugins.Manifest{
				SchemaVersion: 1, ID: "bad.csp", Name: "Bad", Version: "1.0.0",
				UI: &plugins.UILayerSpec{
					SandboxedPanels: []plugins.SandboxedPanelSpec{
						{ID: "p1", Title: "P1", Entry: "panel.html", CSP: "script-src 'unsafe-eval'"},
					},
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateManifest(tc.manifest); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestDecideMergeAuthorizationEnforcesHumanOnlyInvariant(t *testing.T) {
	for _, actor := range []plugins.ActorType{plugins.ActorBot, plugins.ActorAutomation, ""} {
		err := DecideMergeAuthorization(plugins.MergePullRequestRequest{
			Repo:   "MartinAndreev/conduit",
			Number: 42,
			Method: "squash",
			Actor:  actor,
		})
		if !errors.Is(err, plugins.ErrHumanMergeRequired) {
			t.Fatalf("expected ErrHumanMergeRequired for actor=%q, got %v", actor, err)
		}
	}

	if err := DecideMergeAuthorization(plugins.MergePullRequestRequest{
		Repo:   "MartinAndreev/conduit",
		Number: 42,
		Method: "squash",
		Actor:  plugins.ActorHuman,
	}); err != nil {
		t.Fatalf("expected human merge allowed, got %v", err)
	}
}

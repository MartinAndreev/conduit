package pluginsinfra

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// DiscoveredPlugin pairs a validated manifest with its discovery metadata.
type DiscoveredPlugin struct {
	Manifest     plugins.Manifest
	Source       plugins.SourceScope
	ManifestPath string
	BaseDir      string
	Trusted      bool
}

// BuiltinManifests returns the official Conduit 3-layer plugin descriptors
// specified in Spec 020 so the workbench can inspect and manage them immediately.
func BuiltinManifests() []DiscoveredPlugin {
	manifests := []plugins.Manifest{
		{
			SchemaVersion: 1,
			ID:            "conduit.github",
			Name:          "GitHub",
			Version:       "1.0.0",
			Description:   "Pull requests, CI checks, review comments & human-only merge (reuses gh CLI or OS Keychain)",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityGitHost},
				CredentialProvider: "github",
				CredentialEnvVar:   "GITHUB_TOKEN",
				MaxRestarts:        3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotPRPanel, plugins.UISlotKanbanCard, plugins.UISlotSettingsBadge},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.gitlab",
			Name:          "GitLab",
			Version:       "1.0.0",
			Description:   "Merge requests, pipelines & discussions (reuses glab CLI or OS Keychain)",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityGitHost},
				CredentialProvider: "gitlab",
				CredentialEnvVar:   "GITLAB_TOKEN",
				MaxRestarts:        3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotPRPanel, plugins.UISlotKanbanCard},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.linear",
			Name:          "Linear",
			Version:       "1.0.0",
			Description:   "Stories, statuses, comments & Kanban sync powered by Linear API",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "linear",
				CredentialEnvVar:   "LINEAR_API_KEY",
				MaxRestarts:        3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotStoryViewer, plugins.UISlotCommentThread, plugins.UISlotKanbanCard},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.jira",
			Name:          "Jira",
			Version:       "1.0.0",
			Description:   "Workitems, sprint boards & comments via Atlassian Jira",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "jira",
				CredentialEnvVar:   "JIRA_API_TOKEN",
				MaxRestarts:        3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotStoryViewer, plugins.UISlotCommentThread, plugins.UISlotKanbanCard},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.clickup",
			Name:          "ClickUp",
			Version:       "1.0.0",
			Description:   "Lists, tasks, comments & rate-limit-aware sync",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "clickup",
				CredentialEnvVar:   "CLICKUP_API_TOKEN",
				MaxRestarts:        3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotStoryViewer, plugins.UISlotKanbanCard},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.speckit",
			Name:          "GitHub Spec Kit",
			Version:       "1.0.0",
			Description:   "File-based PMProvider reading local specs/ and .specify/ tasks.md in-repo",
			Author:        "Conduit Core",
			Builtin:       true,
			Backend: &plugins.BackendLayerSpec{
				Transport:    plugins.TransportBuiltin,
				Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
				MaxRestarts:  3,
			},
			UI: &plugins.UILayerSpec{
				Slots: []plugins.UISlot{plugins.UISlotStoryViewer, plugins.UISlotKanbanCard},
			},
		},
		{
			SchemaVersion: 1,
			ID:            "conduit.editor-lsp",
			Name:          "Go & TypeScript LSP",
			Version:       "1.0.0",
			Description:   "Declarative Editor-layer LSP profiles for diagnostics, hover docs & go-to-definition",
			Author:        "Conduit Core",
			Builtin:       true,
			Editor: &plugins.EditorLayerSpec{
				LSPProfiles: []plugins.LSPProfileSpec{
					{LanguageID: "go", Command: "gopls", Extensions: []string{".go"}},
					{LanguageID: "typescript", Command: "typescript-language-server", Args: []string{"--stdio"}, Extensions: []string{".ts", ".tsx", ".js", ".jsx"}},
				},
				CodeMirrorExtensions: []string{"lsp-hover", "lsp-definition", "diagnostics-gutter"},
			},
		},
	}

	out := make([]DiscoveredPlugin, 0, len(manifests))
	for _, m := range manifests {
		out = append(out, DiscoveredPlugin{
			Manifest: m,
			Source:   plugins.SourceBuiltin,
			Trusted:  true,
		})
	}
	return out
}

// LoadManifestFile parses and validates a single `plugin.json` file.
func LoadManifestFile(path string) (plugins.Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return plugins.Manifest{}, fmt.Errorf("read manifest %s: %w", path, err)
	}
	var m plugins.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return plugins.Manifest{}, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	if m.SchemaVersion == 0 {
		m.SchemaVersion = plugins.CurrentManifestSchemaVersion
	}
	if err := rules.ValidateManifest(m); err != nil {
		return plugins.Manifest{}, fmt.Errorf("validate manifest %s: %w", path, err)
	}
	return m, nil
}

// DiscoverDir scans a plugins root directory for `<plugin>/plugin.json` manifests.
// Invalid manifests are reported in warnings so a single broken plugin never
// blocks discovery of other plugins or crashes the daemon.
func DiscoverDir(rootDir string, scope plugins.SourceScope, trusted bool) ([]DiscoveredPlugin, []string) {
	if rootDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []string{fmt.Sprintf("read plugin dir %s: %v", rootDir, err)}
	}
	var found []DiscoveredPlugin
	var warnings []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pluginDir := filepath.Join(rootDir, entry.Name())
		manifestPath := filepath.Join(pluginDir, "plugin.json")
		if _, statErr := os.Stat(manifestPath); statErr != nil {
			continue
		}
		m, err := LoadManifestFile(manifestPath)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		m.Builtin = false
		found = append(found, DiscoveredPlugin{
			Manifest:     m,
			Source:       scope,
			ManifestPath: manifestPath,
			BaseDir:      pluginDir,
			Trusted:      trusted,
		})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Manifest.ID < found[j].Manifest.ID })
	return found, warnings
}

package pluginsinfra

import "github.com/MartinAndreev/conduit/internal/plugins"

// BuiltinManifests returns the plugins that are part of Conduit.
func BuiltinManifests() []DiscoveredPlugin {
	manifests := []plugins.Manifest{
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.github",
			Name:          "GitHub",
			Version:       "1.0.0",
			Description:   "Pull requests, CI checks, review comments & human-only merge (reuses gh CLI or OS Keychain)",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityGitHost},
				CredentialProvider: "github",
				CredentialEnvVar:   "GITHUB_TOKEN",
				MaxRestarts:        3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.gitlab",
			Name:          "GitLab",
			Version:       "1.0.0",
			Description:   "Merge requests, pipelines & discussions (reuses glab CLI or OS Keychain)",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityGitHost},
				CredentialProvider: "gitlab",
				CredentialEnvVar:   "GITLAB_TOKEN",
				MaxRestarts:        3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.linear",
			Name:          "Linear",
			Version:       "1.0.0",
			Description:   "Stories, statuses, comments & Kanban sync powered by Linear API",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "linear",
				CredentialEnvVar:   "LINEAR_API_KEY",
				MaxRestarts:        3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.jira",
			Name:          "Jira",
			Version:       "1.0.0",
			Description:   "Workitems, sprint boards & comments via Atlassian Jira",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "jira",
				CredentialEnvVar:   "JIRA_API_TOKEN",
				MaxRestarts:        3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.clickup",
			Name:          "ClickUp",
			Version:       "1.0.0",
			Description:   "Lists, tasks, comments & rate-limit-aware sync",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:          plugins.TransportBuiltin,
				Capabilities:       []plugins.ProviderCapability{plugins.CapabilityPM},
				CredentialProvider: "clickup",
				CredentialEnvVar:   "CLICKUP_API_TOKEN",
				MaxRestarts:        3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.speckit",
			Name:          "GitHub Spec Kit",
			Version:       "1.0.0",
			Description:   "File-based PMProvider reading local specs/ and .specify/ tasks.md in-repo",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelTrustedProcess,
			Backend: &plugins.BackendLayerSpec{
				Transport:    plugins.TransportBuiltin,
				Capabilities: []plugins.ProviderCapability{plugins.CapabilityPM},
				MaxRestarts:  3,
			},
		},
		{
			SchemaVersion: plugins.CurrentManifestSchemaVersion,
			ID:            "conduit.editor-lsp",
			Name:          "Go & TypeScript LSP",
			Version:       "1.0.0",
			Description:   "Language servers for diagnostics, hover docs & go-to-definition",
			Author:        "Conduit Core",
			Builtin:       true,
			Execution:     plugins.LevelDeclarative,
			Contributes: plugins.Contributions{LanguageServers: []plugins.LanguageServerSpec{
				{LanguageID: "go", Command: "gopls", Extensions: []string{".go"}, InstallHint: "go install golang.org/x/tools/gopls@latest"},
				{LanguageID: "typescript", Command: "typescript-language-server", Args: []string{"--stdio"}, Extensions: []string{".ts", ".tsx", ".js", ".jsx"}, InstallHint: "npm install -g typescript-language-server typescript"},
			}},
		},
	}

	out := make([]DiscoveredPlugin, 0, len(manifests))
	for _, m := range manifests {
		out = append(out, DiscoveredPlugin{
			Manifest: m,
			Source:   plugins.SourceBuiltin,
		})
	}
	return out
}

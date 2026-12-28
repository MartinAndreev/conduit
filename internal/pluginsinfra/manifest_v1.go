package pluginsinfra

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// manifestV1 is the first `plugin.json` schema, which Conduit still reads.
type manifestV1 struct {
	ID          string                    `json:"id"`
	Name        string                    `json:"name"`
	Version     string                    `json:"version"`
	Description string                    `json:"description"`
	Author      string                    `json:"author"`
	Homepage    string                    `json:"homepage"`
	Backend     *plugins.BackendLayerSpec `json:"backend"`
	UI          *struct {
		Slots           json.RawMessage `json:"slots"`
		SandboxedPanels json.RawMessage `json:"sandboxed_panels"`
	} `json:"ui"`
	Editor *struct {
		LSPProfiles          []plugins.LanguageServerSpec `json:"lsp_profiles"`
		CodeMirrorExtensions json.RawMessage              `json:"codemirror_extensions"`
	} `json:"editor"`
}

// normalizeV1 rewrites a version 1 manifest as version 2 and derives its
// level. It returns the names of the fields that no longer do anything.
func normalizeV1(raw []byte) (plugins.Manifest, []string, error) {
	var old manifestV1
	if err := json.Unmarshal(raw, &old); err != nil {
		return plugins.Manifest{}, nil, err
	}
	if old.Backend == nil && old.UI == nil && old.Editor == nil {
		return plugins.Manifest{}, nil, fmt.Errorf("plugin manifest must have a backend, ui or editor")
	}
	m := plugins.Manifest{
		SchemaVersion: plugins.CurrentManifestSchemaVersion,
		ID:            old.ID,
		Name:          strings.TrimSpace(old.Name),
		Version:       strings.TrimSpace(old.Version),
		Description:   old.Description,
		Author:        strings.TrimSpace(old.Author),
		Homepage:      strings.TrimSpace(old.Homepage),
		Backend:       old.Backend,
	}
	if m.Backend != nil {
		m.Backend.Command = strings.TrimSpace(m.Backend.Command)
		m.Backend.Methods = nil
	}
	var ignored []string
	if old.UI != nil {
		if len(old.UI.Slots) > 0 {
			ignored = append(ignored, "ui.slots")
		}
		if len(old.UI.SandboxedPanels) > 0 {
			ignored = append(ignored, "ui.sandboxed_panels")
		}
	}
	if old.Editor != nil {
		if len(old.Editor.CodeMirrorExtensions) > 0 {
			ignored = append(ignored, "editor.codemirror_extensions")
		}
		for _, server := range old.Editor.LSPProfiles {
			server.LanguageID = strings.TrimSpace(server.LanguageID)
			server.Command = strings.TrimSpace(server.Command)
			for i, extension := range server.Extensions {
				if !strings.HasPrefix(extension, ".") {
					server.Extensions[i] = "." + extension
				}
			}
			m.Contributes.LanguageServers = append(m.Contributes.LanguageServers, server)
		}
	}
	m.Execution = rules.DecideLevel(m).Required
	return m, ignored, nil
}

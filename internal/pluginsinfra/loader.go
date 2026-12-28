package pluginsinfra

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/MartinAndreev/conduit/internal/buildinfo"
	"github.com/MartinAndreev/conduit/internal/plugins"
	"github.com/MartinAndreev/conduit/internal/plugins/rules"
)

const maxPluginsPerDir = 256

// ErrConduitTooOld reports a plugin that needs a newer Conduit.
var ErrConduitTooOld = errors.New("the plugin does not work with this version of Conduit")

// DiscoveredPlugin pairs a validated manifest with the folder it was read from.
// ContentHash identifies the files that were read together with the manifest.
type DiscoveredPlugin struct {
	Manifest     plugins.Manifest
	Source       plugins.SourceScope
	ManifestPath string
	BaseDir      string
	ContentHash  string
}

// LoadPluginDir reads, hashes and validates one plugin folder. The warnings
// are about a plugin that can still be used.
func LoadPluginDir(ctx context.Context, dir string, scope plugins.SourceScope) (DiscoveredPlugin, []string, error) {
	item, _, warnings, err := loadPluginDir(ctx, dir, scope)
	return item, warnings, err
}

// LoadPluginFiles is LoadPluginDir for callers that also use the files.
func LoadPluginFiles(ctx context.Context, dir string, scope plugins.SourceScope) (DiscoveredPlugin, *PluginFiles, []string, error) {
	item, content, warnings, err := loadPluginDir(ctx, dir, scope)
	if err != nil {
		return DiscoveredPlugin{}, nil, warnings, err
	}
	return item, newPluginFiles(dir, content), warnings, nil
}

func loadPluginDir(ctx context.Context, dir string, scope plugins.SourceScope) (DiscoveredPlugin, folderContent, []string, error) {
	manifestPath := filepath.Join(dir, manifestName)
	fail := func(err error) (DiscoveredPlugin, folderContent, []string, error) {
		return DiscoveredPlugin{}, folderContent{}, nil, fmt.Errorf("plugin %s: %w", manifestPath, err)
	}
	limits := defaultFolderLimits
	limits.skipModules = scope == plugins.SourceDev
	content, err := readFolder(ctx, dir, limits)
	if err != nil {
		return fail(err)
	}
	m, warnings, err := parseManifest(content.manifest)
	if err != nil {
		return fail(err)
	}
	if err := rules.ValidateManifest(m); err != nil {
		return fail(err)
	}
	if decision := rules.DecideConduitVersion(m.MinConduitVersion, buildinfo.Version(), buildinfo.IsDevelopment()); decision.Kind != rules.VersionSupported {
		return fail(fmt.Errorf("%w: %s", ErrConduitTooOld, decision.Reason))
	}
	if err := checkFiles(dir, m); err != nil {
		return fail(err)
	}
	for i := range warnings {
		warnings[i] = fmt.Sprintf("plugin %s: %s", manifestPath, warnings[i])
	}
	return DiscoveredPlugin{Manifest: m, Source: scope, ManifestPath: manifestPath, BaseDir: dir, ContentHash: content.hash}, content, warnings, nil
}

// parseManifest also returns warnings about parts that do nothing.
func parseManifest(raw []byte) (plugins.Manifest, []string, error) {
	var header struct {
		SchemaVersion int             `json:"schema_version"`
		UI            json.RawMessage `json:"ui"`
		Editor        json.RawMessage `json:"editor"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return plugins.Manifest{}, nil, fmt.Errorf("parse manifest: %w", err)
	}
	switch header.SchemaVersion {
	case 0, 1:
		m, ignored, err := normalizeV1(raw)
		if err != nil {
			return plugins.Manifest{}, nil, fmt.Errorf("parse manifest: %w", err)
		}
		if len(ignored) == 0 {
			return m, nil, nil
		}
		return m, []string{strings.Join(ignored, ", ") + " no longer do anything; use contributes with schema_version 2"}, nil
	case plugins.CurrentManifestSchemaVersion:
		if len(header.UI) > 0 || len(header.Editor) > 0 {
			return plugins.Manifest{}, nil, errors.New("schema_version 2 has no ui and editor fields; use contributes")
		}
		var m plugins.Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return plugins.Manifest{}, nil, fmt.Errorf("parse manifest: %w", err)
		}
		if m.Backend == nil && m.Contributes.IsEmpty() {
			return plugins.Manifest{}, nil, errors.New("the plugin has no backend and contributes nothing")
		}
		m.Builtin = false
		if unknown := unknownFields(raw, m); len(unknown) > 0 {
			return m, []string{"unknown fields: " + strings.Join(unknown, ", ")}, nil
		}
		return m, nil, nil
	}
	return plugins.Manifest{}, nil, fmt.Errorf("unsupported plugin schema_version %d", header.SchemaVersion)
}

// checkFiles makes sure that every file the manifest names is in the folder.
func checkFiles(dir string, m plugins.Manifest) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	commands := make([]string, 0, len(m.Contributes.LanguageServers)+1)
	if m.Backend != nil {
		commands = append(commands, m.Backend.Command)
	}
	for _, server := range m.Contributes.LanguageServers {
		commands = append(commands, server.Command)
	}
	for _, command := range commands {
		if decision := rules.ClassifyCommand(command); decision.Kind == rules.CommandInPlugin && !hasProgram(root, decision.File) {
			return fmt.Errorf("command %q is not a file in the plugin folder", command)
		}
	}

	var entries []string
	for _, language := range m.Contributes.Languages {
		entries = append(entries, language.Grammar)
	}
	for _, panel := range m.Contributes.Panels {
		entries = append(entries, panel.Entry)
	}
	for _, renderer := range m.Contributes.Renderers {
		entries = append(entries, renderer.Entry)
	}
	for _, entry := range entries {
		if !hasFile(root, entry) {
			return fmt.Errorf("%q is not a file in the plugin folder", entry)
		}
	}
	return nil
}

func hasFile(root *os.Root, name string) bool {
	info, err := root.Stat(filepath.FromSlash(name))
	return err == nil && info.Mode().IsRegular()
}

// hasProgram also accepts a name without its Windows extension, as the system does.
func hasProgram(root *os.Root, name string) bool {
	if hasFile(root, name) {
		return true
	}
	if runtime.GOOS != "windows" || path.Ext(name) != "" {
		return false
	}
	for extension := range strings.SplitSeq(os.Getenv("PATHEXT"), ";") {
		if extension != "" && hasFile(root, name+extension) {
			return true
		}
	}
	return false
}

// DiscoverDir scans a plugins root directory for `<plugin>/plugin.json`.
// A broken plugin becomes a warning and does not affect the others.
func DiscoverDir(ctx context.Context, rootDir string, scope plugins.SourceScope) ([]DiscoveredPlugin, []string) {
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
	seen := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pluginDir := filepath.Join(rootDir, entry.Name())
		if _, statErr := os.Lstat(filepath.Join(pluginDir, manifestName)); statErr != nil {
			continue
		}
		if seen++; seen > maxPluginsPerDir {
			warnings = append(warnings, fmt.Sprintf("%s has more than %d plugins, the rest are ignored", rootDir, maxPluginsPerDir))
			break
		}
		plugin, pluginWarnings, err := LoadPluginDir(ctx, pluginDir, scope)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		found = append(found, plugin)
		warnings = append(warnings, pluginWarnings...)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Manifest.ID < found[j].Manifest.ID })
	return found, warnings
}

package lspinfra

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lsp/rules"
)

// LoadProfiles joins the user's own profiles (~/.conduit/lsp-profiles.json),
// the built-in ones and those of plugins, in this order of importance, and
// resolves local executable availability. Untrusted repository-local `.conduit/lsp-profiles.json` files
// are intentionally ignored so opening files in an untrusted repository can
// never execute arbitrary commands outside the harness sandbox.
func LoadProfiles(homeDir, _ string, fromPlugins []lsp.Profile) []lsp.Profile {
	var userProfiles []lsp.Profile
	if homeDir != "" {
		userProfiles = readUserProfiles(filepath.Join(homeDir, ".conduit", "lsp-profiles.json"))
	}
	merged := rules.MergeProfiles(userProfiles, rules.DefaultProfiles(), fromPlugins)
	for i := range merged {
		if exe, ok := findProfileExecutable(merged[i], homeDir); ok {
			merged[i].Installed = true
			merged[i].ExecutablePath = exe
		}
		merged[i].Overlaps = rules.DecideOverlaps(merged[i], merged)
	}
	return merged
}

func readUserProfiles(path string) []lsp.Profile {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var wrapper struct {
		Profiles []lsp.Profile `json:"profiles"`
	}
	list := []lsp.Profile{}
	if json.Unmarshal(data, &wrapper) == nil && len(wrapper.Profiles) > 0 {
		list = wrapper.Profiles
	} else if json.Unmarshal(data, &list) != nil {
		return nil
	}
	for i := range list {
		// The order of the servers depends on the source, so the file can't choose it.
		list[i].Source = "user"
		list[i].Plugin = nil
	}
	return list
}

// SaveUserProfiles validates and atomically persists user-configured LSP
// profiles to <homeDir>/.conduit/lsp-profiles.json with 0600 permissions.
func SaveUserProfiles(homeDir string, profiles []lsp.Profile) error {
	dir := strings.TrimSpace(homeDir)
	if dir == "" {
		return errors.New("home directory is required to save user lsp profiles")
	}
	clean := make([]lsp.Profile, 0, len(profiles))
	seen := make(map[string]bool, len(profiles))
	for _, p := range profiles {
		id := strings.TrimSpace(p.ID)
		cmd := strings.TrimSpace(p.Command)
		if id == "" {
			return errors.New("lsp profile id is required")
		}
		if seen[id] {
			return fmt.Errorf("duplicate lsp profile id %q", id)
		}
		seen[id] = true
		if cmd == "" {
			return fmt.Errorf("lsp profile %q command is required", id)
		}
		exts := make([]string, 0, len(p.Extensions))
		for _, rawExt := range p.Extensions {
			e := strings.TrimSpace(rawExt)
			if e == "" {
				continue
			}
			if !strings.HasPrefix(e, ".") {
				e = "." + e
			}
			exts = append(exts, strings.ToLower(e))
		}
		filenames := make([]string, 0, len(p.Filenames))
		for _, rawName := range p.Filenames {
			if name := strings.TrimSpace(rawName); name != "" {
				filenames = append(filenames, name)
			}
		}
		if len(exts)+len(filenames) == 0 {
			return fmt.Errorf("lsp profile %q requires at least one file extension or file name", id)
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = id
		}
		langIDs := make([]string, 0, len(p.LanguageIDs))
		for _, lid := range p.LanguageIDs {
			if s := strings.TrimSpace(lid); s != "" {
				langIDs = append(langIDs, s)
			}
		}
		args := make([]string, 0, len(p.Args))
		for _, a := range p.Args {
			if s := strings.TrimSpace(a); s != "" {
				args = append(args, s)
			}
		}
		clean = append(clean, lsp.Profile{
			ID:          id,
			Name:        name,
			LanguageIDs: langIDs,
			Extensions:  exts,
			Filenames:   filenames,
			Command:     cmd,
			Args:        args,
			RootMarkers: p.RootMarkers,
			InitOptions: p.InitOptions,
			InstallHint: strings.TrimSpace(p.InstallHint),
			Source:      "user",
		})
	}

	cfgDir := filepath.Join(dir, ".conduit")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return fmt.Errorf("create conduit config dir: %w", err)
	}
	payload := struct {
		Profiles []lsp.Profile `json:"profiles"`
	}{Profiles: clean}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("encode lsp profiles: %w", err)
	}
	tmp, err := os.CreateTemp(cfgDir, ".lsp-profiles-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp lsp profiles file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp lsp profiles file: %w", err)
	}
	_ = tmp.Chmod(0o600)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp lsp profiles file: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(cfgDir, "lsp-profiles.json")); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("persist lsp profiles file: %w", err)
	}
	return nil
}

// FindServerExecutable locates an LSP binary across PATH, ~/go/bin, ~/.local/bin,
// and $(go env GOPATH)/bin.
func FindServerExecutable(command, homeDir string) (string, bool) {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return "", false
	}
	if p, err := exec.LookPath(cmd); err == nil && p != "" {
		return p, true
	}
	var candidates []string
	if homeDir != "" {
		candidates = append(candidates,
			filepath.Join(homeDir, "go", "bin", cmd),
			filepath.Join(homeDir, ".local", "bin", cmd),
			filepath.Join(homeDir, ".cargo", "bin", cmd),
		)
	}
	if gopath := strings.TrimSpace(os.Getenv("GOPATH")); gopath != "" {
		candidates = append(candidates, filepath.Join(gopath, "bin", cmd))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return c, true
		}
	}
	return "", false
}

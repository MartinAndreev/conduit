package lspinfra

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lsp"
	"github.com/MartinAndreev/conduit/internal/lsp/rules"
)

// LoadProfiles merges built-in profiles with optional declarative user
// (~/.conduit/lsp-profiles.json) and repo (<worktree>/.conduit/lsp-profiles.json)
// profiles, and resolves local executable availability.
func LoadProfiles(homeDir, worktreeRoot string) []lsp.Profile {
	var userProfiles []lsp.Profile
	if homeDir != "" {
		userProfiles = readProfilesFile(filepath.Join(homeDir, ".conduit", "lsp-profiles.json"), "user")
	}
	var repoProfiles []lsp.Profile
	if worktreeRoot != "" {
		repoProfiles = readProfilesFile(filepath.Join(worktreeRoot, ".conduit", "lsp-profiles.json"), "plugin")
	}
	merged := rules.MergeProfiles(rules.DefaultProfiles(), userProfiles, repoProfiles)
	for i := range merged {
		if exe, ok := FindServerExecutable(merged[i].Command, homeDir); ok {
			merged[i].Installed = true
			merged[i].ExecutablePath = exe
		}
	}
	return merged
}

func readProfilesFile(path, source string) []lsp.Profile {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var wrapper struct {
		Profiles []lsp.Profile `json:"profiles"`
	}
	if json.Unmarshal(data, &wrapper) == nil && len(wrapper.Profiles) > 0 {
		for i := range wrapper.Profiles {
			if wrapper.Profiles[i].Source == "" {
				wrapper.Profiles[i].Source = source
			}
		}
		return wrapper.Profiles
	}
	var list []lsp.Profile
	if json.Unmarshal(data, &list) == nil {
		for i := range list {
			if list[i].Source == "" {
				list[i].Source = source
			}
		}
		return list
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

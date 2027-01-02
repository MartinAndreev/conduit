package claude

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

// userMCP says which MCP servers besides Conduit's a session may use: the ones
// that the user's own claude has. By itself `claude -p` loads the connectors of
// the claude.ai account and the servers added for this project. It leaves out
// the servers added for the user, because Conduit does not load the user's
// settings. It also starts every program that the project names in .mcp.json
// and asks nobody, so a cloned repository could run anything (2.1.358).
type userMCP struct {
	// allowed is false when Conduit cannot tell which servers the project names.
	allowed bool
	// configFile is claude's own file with the servers added for the user.
	configFile string
	// rejected are the servers of .mcp.json that the user has not approved.
	rejected []string
}

// mcpApprovals are the keys of claude's settings about servers of .mcp.json.
type mcpApprovals struct {
	All      bool     `json:"enableAllProjectMcpServers"`
	Enabled  []string `json:"enabledMcpjsonServers"`
	Disabled []string `json:"disabledMcpjsonServers"`
}

func (a *mcpApprovals) add(more mcpApprovals) {
	a.All = a.All || more.All
	a.Enabled = append(a.Enabled, more.Enabled...)
	a.Disabled = append(a.Disabled, more.Disabled...)
}

func (a mcpApprovals) accept(name string) bool {
	return !slices.Contains(a.Disabled, name) && (a.All || slices.Contains(a.Enabled, name))
}

// claudeState is the part of .claude.json about MCP servers.
type claudeState struct {
	Servers  map[string]json.RawMessage `json:"mcpServers"`
	Projects map[string]struct {
		mcpApprovals
		Trusted bool `json:"hasTrustDialogAccepted"`
	} `json:"projects"`
}

func findUserMCP(environment []string, workspace string, conduitServers []provider.MCPServerConfig) userMCP {
	stateFile, settingsFile := claudeUserFiles(environment)
	var state claudeState
	stateErr := readJSON(stateFile, &state)
	var own userMCP
	conduitNames := make([]string, 0, len(conduitServers))
	for _, server := range conduitServers {
		conduitNames = append(conduitNames, server.Name)
	}
	taken := func(name string) bool { return slices.Contains(conduitNames, name) }
	if stateErr == nil && len(state.Servers) > 0 && !slices.ContainsFunc(slices.Collect(maps.Keys(state.Servers)), taken) {
		own.configFile = stateFile
	}

	declared, err := projectServers(workspace)
	if err != nil {
		return own
	}
	own.allowed = true
	var approvals mcpApprovals
	_ = readJSON(settingsFile, &approvals) // Without the file nothing is approved there.
	root, checkout := projectFolders(workspace)
	for _, folder := range slices.Compact([]string{root, checkout}) {
		project, known := state.Projects[filepath.ToSlash(folder)]
		if !known {
			project = state.Projects[folder]
		}
		if !project.Trusted {
			continue // A repository cannot approve its own servers.
		}
		approvals.add(project.mcpApprovals)
		for _, name := range []string{"settings.json", "settings.local.json"} {
			var settings mcpApprovals
			_ = readJSON(filepath.Join(folder, ".claude", name), &settings)
			approvals.add(settings)
		}
	}
	// A bot can write in its worktree, so there an approval counts only for the
	// server as the user's own checkout has it.
	var approved map[string]json.RawMessage
	if checkout != root {
		approved, _ = serversIn(filepath.Join(checkout, ".mcp.json"))
	}
	for name, server := range declared {
		if taken(name) || !approvals.accept(name) || (checkout != root && !sameJSON(server, approved[name])) {
			own.rejected = append(own.rejected, name)
		}
	}
	// A project must not take the name of a server that needs no approval.
	own.rejected = append(own.rejected, conduitNames...)
	slices.Sort(own.rejected)
	own.rejected = slices.Compact(own.rejected)
	return own
}

// claudeUserFiles returns claude's state file and the user's settings file.
func claudeUserFiles(environment []string) (state, settings string) {
	if folder := lookupEnvironment(environment, "CLAUDE_CONFIG_DIR"); folder != "" {
		return filepath.Join(folder, ".claude.json"), filepath.Join(folder, "settings.json")
	}
	home := lookupEnvironment(environment, "HOME")
	if profile := lookupEnvironment(environment, "USERPROFILE"); filepath.Separator == '\\' && profile != "" {
		home = profile
	}
	if home == "" {
		return "", ""
	}
	return filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude", "settings.json")
}

// lookupEnvironment returns the last value of name, which is the one that wins.
func lookupEnvironment(environment []string, name string) string {
	value := ""
	for _, entry := range environment {
		if key, v, ok := strings.Cut(entry, "="); ok && (key == name || filepath.Separator == '\\' && strings.EqualFold(key, name)) {
			value = v
		}
	}
	return value
}

// projectServers collects what every .mcp.json that claude reads declares: in
// the workspace and in each folder above it. The nearest one wins.
func projectServers(workspace string) (map[string]json.RawMessage, error) {
	all := map[string]json.RawMessage{}
	for folder := filepath.Clean(workspace); ; folder = filepath.Dir(folder) {
		servers, err := serversIn(filepath.Join(folder, ".mcp.json"))
		if err != nil {
			return nil, err
		}
		for name, server := range servers {
			if _, nearer := all[name]; !nearer {
				all[name] = server
			}
		}
		if folder == filepath.Dir(folder) {
			return all, nil
		}
	}
}

func serversIn(file string) (map[string]json.RawMessage, error) {
	var config struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := readJSON(file, &config); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return config.Servers, nil
}

// projectFolders returns the root of the project that holds workspace, and the
// user's own checkout when that root is a git worktree of it.
func projectFolders(workspace string) (root, checkout string) {
	workspace = filepath.Clean(workspace)
	for folder := workspace; ; folder = filepath.Dir(folder) {
		info, err := os.Stat(filepath.Join(folder, ".git"))
		if err == nil && info.IsDir() {
			return folder, folder
		}
		if err == nil {
			content, _ := os.ReadFile(filepath.Join(folder, ".git"))
			gitDir, _ := strings.CutPrefix(strings.TrimSpace(string(content)), "gitdir: ")
			if main, _, ok := strings.Cut(filepath.ToSlash(gitDir), "/.git/worktrees/"); ok {
				return folder, filepath.FromSlash(main)
			}
			return folder, folder
		}
		if folder == filepath.Dir(folder) {
			return workspace, workspace
		}
	}
}

func readJSON(file string, into any) error {
	if file == "" {
		return fs.ErrNotExist
	}
	content, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, into)
}

func sameJSON(a, b json.RawMessage) bool {
	var left, right any
	return json.Unmarshal(a, &left) == nil && json.Unmarshal(b, &right) == nil && reflect.DeepEqual(left, right)
}

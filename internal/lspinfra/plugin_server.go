package lspinfra

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/lsp"
	pluginrules "github.com/MartinAndreev/conduit/internal/plugins/rules"
)

// findProfileExecutable finds the program of a profile. A path in a plugin
// profile is a file of the plugin, never of the folder where the daemon runs.
func findProfileExecutable(profile lsp.Profile, homeDir string) (string, bool) {
	if profile.Plugin == nil {
		return FindServerExecutable(profile.Command, homeDir)
	}
	command := pluginrules.ClassifyCommand(profile.Command)
	program := profile.Command
	switch command.Kind {
	case pluginrules.CommandOnPath:
		return FindServerExecutable(program, homeDir)
	case pluginrules.CommandInPlugin:
		program = filepath.Join(profile.Plugin.Dir, filepath.FromSlash(command.File))
	case pluginrules.CommandAbsolute:
	default:
		return "", false
	}
	found, err := exec.LookPath(program)
	return found, err == nil
}

// scopeToPlugin prepares the process of a server that comes from a plugin.
func scopeToPlugin(cmd *exec.Cmd, profile lsp.Profile) {
	if profile.Plugin == nil {
		return
	}
	cmd.Env = pluginServerEnv(os.Environ(), profile.Plugin.ID)
	if pluginrules.ClassifyCommand(profile.Command).Kind == pluginrules.CommandInPlugin {
		cmd.Dir = profile.Plugin.Dir
		return
	}
	// The server starts in the opened project. With "-m" Python would first look
	// for the module there, and so run a file of the project.
	cmd.Env = append(cmd.Env, "PYTHONSAFEPATH=1")
}

// pluginServerEnv leaves out secrets, because the approval doesn't mention any.
// The rest stays: servers need the settings of their toolchain, like JAVA_HOME.
func pluginServerEnv(environ []string, pluginID string) []string {
	env := make([]string, 0, len(environ)+2)
	for _, entry := range environ {
		if name, _, _ := strings.Cut(entry, "="); !pluginrules.IsSecretVariable(name) {
			env = append(env, entry)
		}
	}
	// Python would write __pycache__ in the plugin folder and so change its hash.
	return append(env, "CONDUIT_PLUGIN_ID="+pluginID, "PYTHONDONTWRITEBYTECODE=1")
}

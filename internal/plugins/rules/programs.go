package rules

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

type ProgramKind string

const (
	// ProgramInstalled does only what its own code does.
	ProgramInstalled ProgramKind = "installed"
	// ProgramRunsCode runs the code that its arguments name.
	ProgramRunsCode ProgramKind = "runs_code"
	// ProgramDownloadsCode also fetches that code, maybe a new one at every start.
	ProgramDownloadsCode ProgramKind = "downloads_code"
)

type ProgramDecision struct {
	Kind   ProgramKind
	Reason string
}

var (
	interpreters = []string{
		"node", "nodejs", "deno", "bun", "tsx", "ts-node", "python", "pythonw", "pypy", "py", "ruby", "jruby", "perl", "php",
		"lua", "luajit", "rscript", "julia", "groovy", "osascript", "cscript", "wscript", "java", "javaw", "jbang", "dotnet",
		// These build and run the code of a folder or of a package.
		"go", "cargo",
	}
	// Shells and wrappers start the program that their arguments name.
	programStarters = []string{
		"sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh", "busybox", "cmd", "powershell", "pwsh",
		"env", "nohup", "nice", "timeout", "xargs", "setsid", "sudo", "doas",
	}
	packageRunners = []string{
		"npx", "npm", "pnpm", "pnpx", "yarn", "yarnpkg", "bunx", "corepack", "uv", "uvx", "pipx", "poetry", "pipenv", "dnx",
		"docker", "docker-compose", "podman", "podman-compose", "nerdctl", "nix", "nix-shell",
	}
	// packageCommandsOf are the programs that run packages with one of their commands.
	packageCommandsOf = map[string][]string{"bun": {"x"}, "deno": {"run", "x"}, "go": {"run"}, "dotnet": {"dnx"}}

	programExtensionRe = regexp.MustCompile(`\.(?:exe|cmd|bat|com|ps1)$`)
	programVersionRe   = regexp.MustCompile(`-?[0-9][0-9.]*[a-z]?$`)
)

// DecideProgram says whether a command only starts an installed program or runs
// code that the plugin brings or that comes from the network. The list cannot
// name every such program; it names the ones that plugins and MCP servers use.
func DecideProgram(command string, args []string) ProgramDecision {
	name := programName(command, packageRunners, interpreters, programStarters)
	switch {
	case slices.Contains(packageRunners, name):
		return ProgramDecision{Kind: ProgramDownloadsCode, Reason: "downloads and runs packages"}
	case slices.ContainsFunc(packageCommandsOf[name], func(word string) bool { return slices.Contains(args, word) }):
		return ProgramDecision{Kind: ProgramDownloadsCode, Reason: "can download the code that it runs"}
	case slices.Contains(programStarters, name):
		if startsPackageRunner(args) {
			return ProgramDecision{Kind: ProgramDownloadsCode, Reason: "starts a program that downloads and runs packages"}
		}
		return ProgramDecision{Kind: ProgramRunsCode, Reason: "starts other programs"}
	case slices.Contains(interpreters, name):
		return ProgramDecision{Kind: ProgramRunsCode, Reason: "runs the code that it is given"}
	}
	return ProgramDecision{Kind: ProgramInstalled, Reason: "a program of its own"}
}

func startsPackageRunner(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool {
		return slices.ContainsFunc(strings.FieldsFunc(arg, func(r rune) bool { return strings.ContainsRune(" \t;&|()\"'`", r) }), func(word string) bool {
			return slices.Contains(packageRunners, programName(word, packageRunners))
		})
	})
}

func programBase(command string) string {
	base := path.Base(strings.ReplaceAll(command, `\`, "/"))
	return programExtensionRe.ReplaceAllString(strings.TrimRight(strings.ToLower(base), ". "), "")
}

// programName returns the name in lists that command stands for: python for
// Python3.13.exe.
func programName(command string, lists ...[]string) string {
	base := programBase(command)
	for _, name := range []string{base, programVersionRe.ReplaceAllString(base, "")} {
		if slices.ContainsFunc(lists, func(list []string) bool { return slices.Contains(list, name) }) {
			return name
		}
	}
	return base
}

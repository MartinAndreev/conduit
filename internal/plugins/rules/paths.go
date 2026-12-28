package rules

import (
	"path"
	"regexp"
	"strings"
)

type CommandKind string

const (
	// CommandOnPath is a bare program name that the system looks up in PATH.
	CommandOnPath CommandKind = "on_path"
	// CommandInPlugin is a file in the plugin folder.
	CommandInPlugin CommandKind = "in_plugin"
	CommandAbsolute CommandKind = "absolute"
	CommandInvalid  CommandKind = "invalid"
)

// CommandDecision classifies a command. File is set for CommandInPlugin: the
// path relative to the plugin folder, with forward slashes.
type CommandDecision struct {
	Kind   CommandKind
	Reason string
	File   string
}

const maxPathLength = 512

var (
	drivePathRe = regexp.MustCompile(`^[A-Za-z]:/`)
	// Windows also finds .git by its short name.
	gitShortNameRe = regexp.MustCompile(`(?i)^git~\d+$`)
)

// ClassifyCommand reads both separators on every system, so a manifest means
// the same everywhere.
func ClassifyCommand(command string) CommandDecision {
	invalid := func(reason string) CommandDecision {
		return CommandDecision{Kind: CommandInvalid, Reason: reason}
	}
	if command == "" || strings.TrimSpace(command) != command {
		return invalid("command is empty or has spaces around it")
	}
	if len(command) > maxPathLength {
		return invalid("command is too long")
	}
	if !isPlainLine(command) {
		return invalid("command has invisible characters")
	}
	slashed := strings.ReplaceAll(command, `\`, "/")
	if hasParentSegment(slashed) {
		return invalid("command must not contain ..")
	}
	switch {
	case strings.HasPrefix(slashed, "//"):
		return invalid("command must not be a network path")
	case strings.HasPrefix(command, "/"), drivePathRe.MatchString(slashed):
		return CommandDecision{Kind: CommandAbsolute, Reason: "absolute path"}
	case strings.HasPrefix(command, `\`):
		return invalid("command path has no drive")
	case strings.Contains(slashed, ":"):
		return invalid("command must not contain a colon")
	case !strings.Contains(slashed, "/"):
		if slashed == "." {
			return invalid("command is a folder")
		}
		return CommandDecision{Kind: CommandOnPath, Reason: "program name"}
	}
	file := path.Clean(slashed)
	if reason := unsafePathReason(file); reason != "" {
		return invalid("command " + reason)
	}
	return CommandDecision{Kind: CommandInPlugin, Reason: "file in the plugin folder", File: file}
}

// unsafePathReason says why p is not a plain relative path in the plugin
// folder, or returns "". The .git folder is refused because the content hash
// leaves it out, so its files can change without a new approval.
func unsafePathReason(p string) string {
	switch {
	case p == "" || p == ".":
		return "path is empty"
	case len(p) > maxPathLength:
		return "path is too long"
	case !isPlainLine(p):
		return "path has invisible characters"
	case strings.ContainsAny(p, `\:`):
		return `path must use / and no \ or :`
	case strings.HasPrefix(p, "/"), hasParentSegment(p):
		return "path must stay in the plugin folder"
	case path.Clean(p) != p:
		return "path is not in its shortest form"
	}
	for segment := range strings.SplitSeq(p, "/") {
		if IsGitFolderName(segment) {
			return "path must not be in .git"
		}
		if strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
			return "path has a name that ends with a dot or a space"
		}
	}
	return ""
}

// IsGitFolderName reports whether a file system may open name as `.git`.
func IsGitFolderName(name string) bool {
	return strings.EqualFold(strings.TrimRight(name, ". "), ".git") || gitShortNameRe.MatchString(name)
}

func hasParentSegment(slashed string) bool {
	for segment := range strings.SplitSeq(slashed, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

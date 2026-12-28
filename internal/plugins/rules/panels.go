package rules

import (
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	// PanelTicketLifetime is how long a panel URL waits for its first load.
	PanelTicketLifetime = time.Minute
	// PanelIdleLifetime ends sessions of windows that closed without saying so.
	PanelIdleLifetime = 12 * time.Hour
)

type PanelSessionKind string

const (
	PanelSessionLive  PanelSessionKind = "live"
	PanelSessionEnded PanelSessionKind = "ended"
)

// PanelSessionFacts compare a session with its plugin as it is now.
type PanelSessionFacts struct {
	PluginKnown   bool
	PluginEnabled bool
	PluginMayRun  bool
	SameContent   bool
	Loaded        bool
	SinceOpened   time.Duration
	SinceUsed     time.Duration
}

type PanelSessionDecision struct {
	Kind   PanelSessionKind
	Reason string
}

// DecidePanelSession says whether a session may still be used.
func DecidePanelSession(f PanelSessionFacts) PanelSessionDecision {
	ended := func(reason string) PanelSessionDecision {
		return PanelSessionDecision{Kind: PanelSessionEnded, Reason: reason}
	}
	switch {
	case !f.PluginKnown:
		return ended("the plugin was removed")
	case !f.PluginMayRun:
		return ended("the plugin needs a new approval")
	case !f.PluginEnabled:
		return ended("the plugin was turned off")
	case !f.SameContent:
		return ended("the plugin has new files")
	case !f.Loaded && f.SinceOpened > PanelTicketLifetime:
		return ended("the panel was not loaded in time")
	case f.SinceUsed > PanelIdleLifetime:
		return ended("the panel was not used for a long time")
	}
	return PanelSessionDecision{Kind: PanelSessionLive, Reason: "the plugin is on and unchanged"}
}

type PanelOpenKind string

const (
	PanelOpenAllowed   PanelOpenKind = "allowed"
	PanelOpenInvalid   PanelOpenKind = "invalid"
	PanelOpenProtected PanelOpenKind = "protected"
	PanelOpenWrongType PanelOpenKind = "wrong_type"
)

// PanelOpenFacts are the request for a session. OpenedFile is the project file
// that a human opened with a renderer.
type PanelOpenFacts struct {
	View       plugins.PanelView
	ProjectID  string
	WorktreeID string
	OpenedFile string
}

type PanelOpenDecision struct {
	Kind   PanelOpenKind
	Reason string
}

// DecidePanelOpen checks what a new session asks for.
func DecidePanelOpen(f PanelOpenFacts) PanelOpenDecision {
	invalid := func(reason string) PanelOpenDecision {
		return PanelOpenDecision{Kind: PanelOpenInvalid, Reason: reason}
	}
	switch {
	case f.WorktreeID != "" && f.ProjectID == "":
		return invalid("worktree_id needs a project_id")
	case f.OpenedFile == "":
		return PanelOpenDecision{Kind: PanelOpenAllowed, Reason: "no file"}
	case !f.View.Renderer:
		return invalid("path is only for a renderer")
	case f.ProjectID == "":
		return invalid("path needs a project_id")
	}
	switch file := DecideProjectFile(f.OpenedFile); file.Kind {
	case ProjectFileInvalid:
		return invalid(file.Reason)
	case ProjectFileProtected:
		return PanelOpenDecision{Kind: PanelOpenProtected, Reason: file.Reason}
	}
	name := foldName(path.Base(f.OpenedFile))
	if !slices.ContainsFunc(f.View.Extensions, func(extension string) bool {
		return strings.HasSuffix(name, foldName(extension))
	}) {
		return PanelOpenDecision{Kind: PanelOpenWrongType, Reason: "this renderer does not open files of this type"}
	}
	return PanelOpenDecision{Kind: PanelOpenAllowed, Reason: "the renderer opens this type of file"}
}

type PanelCommandKind string

const (
	PanelCommandAllowed       PanelCommandKind = "allowed"
	PanelCommandUnknown       PanelCommandKind = "unknown"
	PanelCommandNotPermitted  PanelCommandKind = "not_permitted"
	PanelCommandNotDeclared   PanelCommandKind = "not_declared"
	PanelCommandNeedsAProject PanelCommandKind = "needs_a_project"
)

// PanelCommandFacts are one command and the rights of its session. Path is for
// files.read and Method for backend.call.
type PanelCommandFacts struct {
	Command     plugins.PanelCommand
	Permissions []plugins.Permission
	Methods     []plugins.MethodSpec
	HasProject  bool
	OpenedFile  string
	Path        string
	Method      string
}

type PanelCommandDecision struct {
	Kind   PanelCommandKind
	Reason string
}

// DecidePanelCommand says whether a panel may use a command.
func DecidePanelCommand(f PanelCommandFacts) PanelCommandDecision {
	allowed := func(reason string) PanelCommandDecision {
		return PanelCommandDecision{Kind: PanelCommandAllowed, Reason: reason}
	}
	permitted := func(permission plugins.Permission) PanelCommandDecision {
		if slices.Contains(f.Permissions, permission) {
			return allowed("the plugin has the permission")
		}
		return PanelCommandDecision{Kind: PanelCommandNotPermitted, Reason: "the plugin does not have the permission " + string(permission)}
	}
	switch f.Command {
	case plugins.CommandFilesRead:
		if !f.HasProject {
			return PanelCommandDecision{Kind: PanelCommandNeedsAProject, Reason: "the panel is not open in a project"}
		}
		if f.OpenedFile != "" && f.Path == f.OpenedFile {
			return allowed("the user opened this file")
		}
		return permitted(plugins.PermissionFilesRead)
	case plugins.CommandClipboardWrite:
		return permitted(plugins.PermissionClipboardWrite)
	case plugins.CommandChatCompose:
		return permitted(plugins.PermissionChatCompose)
	case plugins.CommandBackendCall:
		if slices.ContainsFunc(f.Methods, func(m plugins.MethodSpec) bool { return m.Name == f.Method }) {
			return allowed("the manifest declares the method")
		}
		return PanelCommandDecision{Kind: PanelCommandNotDeclared, Reason: "the method is not in backend.methods"}
	case plugins.CommandBackendCancel, plugins.CommandStorageGet, plugins.CommandStorageSet:
		return allowed("only touches data of the plugin")
	}
	return PanelCommandDecision{Kind: PanelCommandUnknown, Reason: "unknown command"}
}

type ProjectFileKind string

const (
	ProjectFileAllowed   ProjectFileKind = "allowed"
	ProjectFileInvalid   ProjectFileKind = "invalid"
	ProjectFileProtected ProjectFileKind = "protected"
)

type ProjectFileDecision struct {
	Kind   ProjectFileKind
	Reason string
}

var (
	protectedFolders = []string{".ssh", ".aws", ".azure", ".gnupg", ".kube", ".docker"}
	protectedNames   = []string{
		".envrc", ".npmrc", ".pypirc", ".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd", ".dockercfg", ".vault-token",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "credentials", "credentials.json", "secrets.json", "secrets.yml", "secrets.yaml", "secrets.toml",
	}
	protectedExtensions = []string{".env", ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk", ".tfstate"}
	harmlessEnvEndings  = []string{".example", ".sample", ".template", ".dist"}
)

// DecideProjectFile accepts a relative path with forward slashes and refuses
// the files that usually hold passwords and keys. Callers check both the path
// from the panel and the path that its links lead to.
func DecideProjectFile(p string) ProjectFileDecision {
	protected := ProjectFileDecision{Kind: ProjectFileProtected, Reason: "panels cannot read files that hold passwords or keys"}
	for segment := range strings.SplitSeq(p, "/") {
		if IsGitFolderName(segment) {
			return ProjectFileDecision{Kind: ProjectFileProtected, Reason: "panels cannot read .git"}
		}
	}
	if reason := unsafePathReason(p); reason != "" {
		return ProjectFileDecision{Kind: ProjectFileInvalid, Reason: reason}
	}
	segments := strings.Split(foldName(p), "/")
	for _, folder := range segments[:len(segments)-1] {
		if slices.Contains(protectedFolders, folder) {
			return protected
		}
	}
	name := segments[len(segments)-1]
	if slices.Contains(protectedNames, name) || slices.Contains(protectedExtensions, path.Ext(name)) {
		return protected
	}
	if strings.HasPrefix(name, ".env.") && !slices.Contains(harmlessEnvEndings, path.Ext(name)) {
		return protected
	}
	return ProjectFileDecision{Kind: ProjectFileAllowed, Reason: "a file in the project"}
}

// foldName makes names equal when a file system that ignores case opens the
// same file for them.
func foldName(name string) string {
	return strings.Map(func(r rune) rune {
		smallest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			smallest = min(smallest, next)
		}
		return unicode.ToLower(smallest)
	}, name)
}

type PanelAssetKind string

const (
	PanelAssetAllowed PanelAssetKind = "allowed"
	PanelAssetHidden  PanelAssetKind = "hidden"
)

type PanelAssetDecision struct {
	Kind   PanelAssetKind
	Reason string
}

// DecidePanelAsset says whether an html page of a plugin may load a file of
// the plugin folder.
func DecidePanelAsset(p string) PanelAssetDecision {
	hidden := func(reason string) PanelAssetDecision {
		return PanelAssetDecision{Kind: PanelAssetHidden, Reason: reason}
	}
	if reason := unsafePathReason(p); reason != "" {
		return hidden(reason)
	}
	if foldName(p) == "plugin.json" {
		return hidden("the manifest is not for panels")
	}
	for segment := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(segment, ".") {
			return hidden("hidden files are not for panels")
		}
	}
	return PanelAssetDecision{Kind: PanelAssetAllowed, Reason: "a file of the plugin"}
}

package plugins

import (
	"encoding/json"
	"slices"
	"time"
)

const CurrentManifestSchemaVersion = 2

// ExecutionLevel says how much a plugin may do on this computer.
type ExecutionLevel string

const (
	LevelData           ExecutionLevel = "data"
	LevelDeclarative    ExecutionLevel = "declarative"
	LevelSandboxedUI    ExecutionLevel = "sandboxed-ui"
	LevelTrustedProcess ExecutionLevel = "trusted-process"
)

var executionLevels = []ExecutionLevel{LevelData, LevelDeclarative, LevelSandboxedUI, LevelTrustedProcess}

// Rank orders the levels from the lowest. It is -1 for an unknown level.
func (l ExecutionLevel) Rank() int { return slices.Index(executionLevels, l) }

// Permission is something that a panel or the process of a plugin may ask of Conduit.
type Permission string

const (
	PermissionFilesRead      Permission = "files.read"
	PermissionClipboardWrite Permission = "clipboard.write"
	PermissionChatCompose    Permission = "chat.compose"

	// These are for requests of the plugin's own process.
	PermissionNotificationsCreate Permission = "notifications.create"
	PermissionThreadsRead         Permission = "threads.read"
	PermissionMessagesRead        Permission = "messages.read"
	PermissionMessagesSend        Permission = "messages.send"
	PermissionCardsRead           Permission = "cards.read"
	PermissionCardsWrite          Permission = "cards.write"
	PermissionAgentsRun           Permission = "agents.run"
)

// AccessMode says whether a method or a tool only reads or also changes data.
type AccessMode string

const (
	AccessRead  AccessMode = "read"
	AccessWrite AccessMode = "write"
)

// TransportKind identifies how a plugin backend runs.
type TransportKind string

const (
	TransportStdioJSONRPC TransportKind = "stdio_jsonrpc"
	TransportMCPStdio     TransportKind = "mcp_stdio"
	TransportBuiltin      TransportKind = "builtin"
)

// ProviderCapability identifies typed provider contracts implemented by a plugin.
type ProviderCapability string

const (
	CapabilityPM      ProviderCapability = "pm"
	CapabilityGitHost ProviderCapability = "git_host"
)

// MethodSpec is a backend method that panels and tools of the plugin may call.
type MethodSpec struct {
	Name      string     `json:"name"`
	Access    AccessMode `json:"access"`
	TimeoutMS int        `json:"timeout_ms,omitempty"`
}

// BackendLayerSpec defines the plugin's own process.
type BackendLayerSpec struct {
	Transport          TransportKind        `json:"transport"`
	Command            string               `json:"command,omitempty"`
	Args               []string             `json:"args,omitempty"`
	Start              StartMode            `json:"start,omitempty"`
	Capabilities       []ProviderCapability `json:"capabilities,omitempty"`
	CredentialProvider string               `json:"credential_provider,omitempty"`
	CredentialEnvVar   string               `json:"credential_env_var,omitempty"`
	EnvPassthrough     []string             `json:"env_passthrough,omitempty"`
	HealthTimeoutMS    int                  `json:"health_timeout_ms,omitempty"`
	MaxRestarts        int                  `json:"max_restarts,omitempty"`
	Methods            []MethodSpec         `json:"methods,omitempty"`
	Connections        *ConnectionsSpec     `json:"connections,omitempty"`
}

// CredentialVariable is the environment variable that carries the credential.
func (b BackendLayerSpec) CredentialVariable() string {
	if b.CredentialEnvVar != "" {
		return b.CredentialEnvVar
	}
	return "CONDUIT_PLUGIN_TOKEN"
}

// ToolSpec is an agent tool that calls one backend method.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
	Access      AccessMode      `json:"access"`
	Method      string          `json:"method"`
}

// CommentSpec holds the comment markers of a contributed language.
type CommentSpec struct {
	Line  string   `json:"line,omitempty"`
	Block []string `json:"block,omitempty"`
}

// LanguageSpec contributes an editor language with a TextMate grammar.
type LanguageSpec struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Extensions []string     `json:"extensions,omitempty"`
	Filenames  []string     `json:"filenames,omitempty"`
	Grammar    string       `json:"grammar"`
	ScopeName  string       `json:"scope_name"`
	Comments   *CommentSpec `json:"comments,omitempty"`
	Brackets   [][]string   `json:"brackets,omitempty"`
}

// LanguageServerSpec contributes a language server started by its command.
type LanguageServerSpec struct {
	LanguageID  string   `json:"language_id"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	Extensions  []string `json:"extensions,omitempty"`
	Filenames   []string `json:"filenames,omitempty"`
	InstallHint string   `json:"install_hint,omitempty"`
}

type PanelLocation string

const (
	PanelCenter PanelLocation = "center"
	PanelRight  PanelLocation = "right"
)

type PanelKind string

const (
	PanelComponents PanelKind = "components"
	PanelHTML       PanelKind = "html"
)

// PanelSpec contributes a tab in the center or in the right panel.
type PanelSpec struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Icon     string        `json:"icon,omitempty"`
	Location PanelLocation `json:"location"`
	Kind     PanelKind     `json:"kind"`
	Entry    string        `json:"entry"`
}

// RendererSpec contributes an HTML viewer for a kind of content or for files.
type RendererSpec struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Kind       string   `json:"kind"`
	Extensions []string `json:"extensions,omitempty"`
	Binary     bool     `json:"binary,omitempty"`
	Entry      string   `json:"entry"`
}

// Contributions lists everything a plugin adds to Conduit.
type Contributions struct {
	Languages       []LanguageSpec       `json:"languages,omitempty"`
	LanguageServers []LanguageServerSpec `json:"language_servers,omitempty"`
	Panels          []PanelSpec          `json:"panels,omitempty"`
	Renderers       []RendererSpec       `json:"renderers,omitempty"`
	Tools           []ToolSpec           `json:"tools,omitempty"`
}

// IsEmpty reports whether the plugin adds nothing.
func (c Contributions) IsEmpty() bool {
	return len(c.Languages)+len(c.LanguageServers)+len(c.Panels)+len(c.Renderers)+len(c.Tools) == 0
}

// Manifest models `plugin.json`, schema version 2. Version 1 files are
// normalized to it when they are loaded.
type Manifest struct {
	SchemaVersion     int               `json:"schema_version"`
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Version           string            `json:"version"`
	Description       string            `json:"description,omitempty"`
	Author            string            `json:"author,omitempty"`
	Homepage          string            `json:"homepage,omitempty"`
	MinConduitVersion string            `json:"min_conduit_version,omitempty"`
	Execution         ExecutionLevel    `json:"execution"`
	Permissions       []Permission      `json:"permissions,omitempty"`
	Events            []EventKind       `json:"events,omitempty"`
	Builtin           bool              `json:"builtin,omitempty"`
	Backend           *BackendLayerSpec `json:"backend,omitempty"`
	Contributes       Contributions     `json:"contributes"`
}

// StartsOnDemand reports whether the process runs only while it has work.
func (m Manifest) StartsOnDemand() bool {
	return m.Backend != nil && m.Backend.Start == StartOnDemand
}

// SourceScope identifies where a plugin manifest was discovered.
type SourceScope string

const (
	SourceBuiltin   SourceScope = "builtin"
	SourceUserDir   SourceScope = "user_dir"
	SourceWorkspace SourceScope = "workspace"
	// SourceDev is a folder that its author works on. Conduit uses it in place.
	SourceDev SourceScope = "dev"
)

// LifecycleState captures the runtime isolation state of a plugin.
type LifecycleState string

const (
	StateDiscovered LifecycleState = "discovered"
	StateReady      LifecycleState = "ready"
	StateStarting   LifecycleState = "starting"
	StateRunning    LifecycleState = "running"
	// StateSleeping: the process starts by itself when there is work for it.
	StateSleeping LifecycleState = "sleeping"
	StateDegraded LifecycleState = "degraded"
	StateCrashed  LifecycleState = "crashed"
	StateStopped  LifecycleState = "stopped"
	StateDisabled LifecycleState = "disabled"
)

// RuntimeSnapshot is the redacted read model exposed by the daemon HTTP API.
type RuntimeSnapshot struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Version      string      `json:"version"`
	Description  string      `json:"description,omitempty"`
	Author       string      `json:"author,omitempty"`
	Source       SourceScope `json:"source"`
	ManifestPath string      `json:"manifest_path,omitempty"`
	Builtin      bool        `json:"builtin"`
	Enabled      bool        `json:"enabled"`
	// Trusted is true when the plugin may run now. Approval says why.
	Trusted       bool           `json:"trusted"`
	State         LifecycleState `json:"state"`
	Approval      ApprovalView   `json:"approval"`
	Access        AccessSummary  `json:"access"`
	PID           int            `json:"pid,omitempty"`
	RestartCount  int            `json:"restart_count"`
	MaxRestarts   int            `json:"max_restarts"`
	LastExitCode  *int           `json:"last_exit_code,omitempty"`
	LastError     string         `json:"last_error,omitempty"`
	LastHealthMS  int64          `json:"last_health_ms,omitempty"`
	LastHealthyAt *time.Time     `json:"last_healthy_at,omitempty"`
	StartedAt     *time.Time     `json:"started_at,omitempty"`
	StderrTail    []string       `json:"stderr_tail,omitempty"`
	// AgentTools are the tools that agents have from this plugin right now.
	AgentTools []AgentTool `json:"agent_tools,omitempty"`
	// AgentStartsStopped: the user does not let the plugin start agents.
	AgentStartsStopped bool `json:"agent_starts_stopped,omitempty"`
	// WritableConnections are the names of the connections that can change data.
	WritableConnections []string `json:"writable_connections,omitempty"`
	Manifest            Manifest `json:"manifest"`
	// WaitingUpdate asks for new rights. This version works until a human allows it.
	WaitingUpdate *InstallPreview `json:"waiting_update,omitempty"`
	// Development is set for a linked folder.
	Development *DevelopmentStatus `json:"development,omitempty"`
}

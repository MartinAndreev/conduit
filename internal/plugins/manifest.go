package plugins

import "time"

const CurrentManifestSchemaVersion = 1

// TransportKind identifies how a Layer-1 backend plugin executes.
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

// UISlot identifies standardized Conduit workbench slots a plugin can populate.
type UISlot string

const (
	UISlotStoryViewer   UISlot = "story_viewer"
	UISlotCommentThread UISlot = "comment_thread"
	UISlotKanbanCard    UISlot = "kanban_card"
	UISlotPRPanel       UISlot = "pr_panel"
	UISlotSettingsBadge UISlot = "settings_badge"
)

// BackendLayerSpec defines Layer 1 (out-of-process / MCP provider runtime).
type BackendLayerSpec struct {
	Transport          TransportKind        `json:"transport"`
	Command            string               `json:"command,omitempty"`
	Args               []string             `json:"args,omitempty"`
	Capabilities       []ProviderCapability `json:"capabilities,omitempty"`
	CredentialProvider string               `json:"credential_provider,omitempty"`
	CredentialEnvVar   string               `json:"credential_env_var,omitempty"`
	EnvPassthrough     []string             `json:"env_passthrough,omitempty"`
	HealthTimeoutMS    int                  `json:"health_timeout_ms,omitempty"`
	MaxRestarts        int                  `json:"max_restarts,omitempty"`
}

// SandboxedPanelSpec defines an optional MCP-Apps-style sandboxed UI panel.
type SandboxedPanelSpec struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Entry       string   `json:"entry"`
	CSP         string   `json:"csp,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

// UILayerSpec defines Layer 2 (standardized UI slots + optional sandboxed panels).
type UILayerSpec struct {
	Slots           []UISlot             `json:"slots,omitempty"`
	SandboxedPanels []SandboxedPanelSpec `json:"sandboxed_panels,omitempty"`
}

// LSPProfileSpec defines a declarative language server profile contributed by Layer 3.
type LSPProfileSpec struct {
	LanguageID string   `json:"language_id"`
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
}

// EditorLayerSpec defines Layer 3 (declarative LSP profiles & CodeMirror 6 extensions).
type EditorLayerSpec struct {
	LSPProfiles          []LSPProfileSpec `json:"lsp_profiles,omitempty"`
	CodeMirrorExtensions []string         `json:"codemirror_extensions,omitempty"`
}

// Manifest models the `plugin.json` schema for Conduit's 3-layer plugin platform.
type Manifest struct {
	SchemaVersion int              `json:"schema_version"`
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Version       string           `json:"version"`
	Description   string           `json:"description,omitempty"`
	Author        string           `json:"author,omitempty"`
	Homepage      string           `json:"homepage,omitempty"`
	Builtin       bool             `json:"builtin,omitempty"`
	Backend       *BackendLayerSpec `json:"backend,omitempty"`
	UI            *UILayerSpec      `json:"ui,omitempty"`
	Editor        *EditorLayerSpec  `json:"editor,omitempty"`
}

// SourceScope identifies where a plugin manifest was discovered.
type SourceScope string

const (
	SourceBuiltin   SourceScope = "builtin"
	SourceUserDir   SourceScope = "user_dir"
	SourceWorkspace SourceScope = "workspace"
)

// LifecycleState captures the runtime isolation state of a plugin.
type LifecycleState string

const (
	StateDiscovered LifecycleState = "discovered"
	StateReady      LifecycleState = "ready"
	StateStarting   LifecycleState = "starting"
	StateRunning    LifecycleState = "running"
	StateDegraded   LifecycleState = "degraded"
	StateCrashed    LifecycleState = "crashed"
	StateStopped    LifecycleState = "stopped"
	StateDisabled   LifecycleState = "disabled"
)

// LayerSummary is a compact UI-friendly overview of which 3 layers a plugin activates.
type LayerSummary struct {
	Backend bool `json:"backend"`
	UI      bool `json:"ui"`
	Editor  bool `json:"editor"`
}

// RuntimeSnapshot is the redacted read model exposed by the daemon HTTP API.
type RuntimeSnapshot struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Version            string         `json:"version"`
	Description        string         `json:"description,omitempty"`
	Author             string         `json:"author,omitempty"`
	Source             SourceScope    `json:"source"`
	ManifestPath       string         `json:"manifest_path,omitempty"`
	Builtin            bool           `json:"builtin"`
	Enabled            bool           `json:"enabled"`
	Trusted            bool           `json:"trusted"`
	State              LifecycleState `json:"state"`
	Layers             LayerSummary   `json:"layers"`
	PID                int            `json:"pid,omitempty"`
	RestartCount       int            `json:"restart_count"`
	MaxRestarts        int            `json:"max_restarts"`
	LastExitCode       *int           `json:"last_exit_code,omitempty"`
	LastError          string         `json:"last_error,omitempty"`
	LastHealthMS       int64          `json:"last_health_ms,omitempty"`
	LastHealthyAt      *time.Time     `json:"last_healthy_at,omitempty"`
	StartedAt          *time.Time     `json:"started_at,omitempty"`
	StderrTail         []string       `json:"stderr_tail,omitempty"`
	Manifest           Manifest       `json:"manifest"`
}

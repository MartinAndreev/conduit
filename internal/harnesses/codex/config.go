package codex

import (
	"time"

	internalid "github.com/MartinAndreev/conduit/internal/id"
	processruntime "github.com/MartinAndreev/conduit/internal/process"
)

// SandboxMode selects the project-root access of the Conduit permission
// profile the App Server is launched with (see launch.go): workspace-write
// writes the project roots, read-only only reads them. It is never sent as the
// thread/start sandbox parameter, which would override the profile.
type SandboxMode string

const (
	SandboxReadOnly       SandboxMode = "read-only"
	SandboxWorkspaceWrite SandboxMode = "workspace-write"
)

type ApprovalPolicy string

const (
	ApprovalNever     ApprovalPolicy = "never"
	ApprovalOnRequest ApprovalPolicy = "on-request"
)

// onlyMCPApprovals is the policy of a read-only session: Codex asks about tools
// of MCP servers that are not read-only, and refuses the rest by itself.
type onlyMCPApprovals struct{}

func (onlyMCPApprovals) MarshalJSON() ([]byte, error) {
	return []byte(`{"granular":{"sandbox_approval":false,"rules":false,"skill_approval":false,"request_permissions":false,"mcp_elicitations":true}}`), nil
}

type ReasoningEffort string

const (
	ReasoningMinimal    ReasoningEffort = "minimal"
	ReasoningLow        ReasoningEffort = "low"
	ReasoningMedium     ReasoningEffort = "medium"
	ReasoningHigh       ReasoningEffort = "high"
	ReasoningXHigh      ReasoningEffort = "xhigh"
	ReasoningMax        ReasoningEffort = "max"
	ReasoningUltra      ReasoningEffort = "ultra"
	ReasoningPersistent ReasoningEffort = "persistent"
)

// Config contains typed adapter launch policy. Credentials stay in the inherited
// process environment and are never copied into events or requests.
type Config struct {
	ExecutablePath string
	Sandbox        SandboxMode
	Approval       ApprovalPolicy
	Reasoning      ReasoningEffort
	Ephemeral      bool
	EventBuffer    int
	CloseGrace     time.Duration
	// MaxLineBytes bounds one native JSON-RPC line read from the App Server.
	// A line above the bound stops the transport and loses the session
	// visibly. Large command items arrive as single lines, so the default is
	// generous (128 MiB); nonpositive values select the default.
	MaxLineBytes int
	Launcher     processruntime.Launcher
	Now          func() time.Time
	NewID        func(prefix string) (string, error)
}

const defaultMaxLineBytes = 128 * 1024 * 1024

func withDefaults(config Config) Config {
	if config.ExecutablePath == "" {
		config.ExecutablePath = "codex"
	}
	if config.Sandbox == "" {
		config.Sandbox = SandboxWorkspaceWrite
	}
	if config.Approval == "" {
		config.Approval = ApprovalNever
	}
	if config.Reasoning == "" {
		config.Reasoning = ReasoningLow
	}
	if config.EventBuffer < 1 {
		config.EventBuffer = 256
	}
	if config.MaxLineBytes < 1 {
		config.MaxLineBytes = defaultMaxLineBytes
	}
	if config.CloseGrace <= 0 {
		config.CloseGrace = 2 * time.Second
	}
	if config.Launcher == nil {
		config.Launcher = processruntime.ExecLauncher{}
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.NewID == nil {
		config.NewID = internalid.New
	}
	return config
}

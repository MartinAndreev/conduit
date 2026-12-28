// Package mcp defines core domain identities, capabilities, role vocabulary,
// session lease metadata, approval binding contracts, audit records, and typed
// errors for the internal Conduit MCP server. It performs no I/O and depends
// strictly inward on internal/mcp/rules.
package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/MartinAndreev/conduit/internal/mcp/rules"
)

// DefaultTokenEnv is the default environment variable carrying the ephemeral
// MCP session token between the lease owner and `conduit mcp-bridge`.
const DefaultTokenEnv = "CONDUIT_MCP_TOKEN"

// LeaseID uniquely identifies one ephemeral MCP session lease.
type LeaseID string

// Type aliases re-exported from internal/mcp/rules so dependency direction stays
// strictly owner (internal/mcp) -> rules (internal/mcp/rules).
type (
	Role       = rules.Role
	ScopeKind  = rules.ScopeKind
	ToolScope  = rules.ToolScope
	Capability = rules.Capability
	ToolName   = rules.ToolName
	ToolSpec   = rules.ToolSpec
)

const (
	RoleArchitect = rules.RoleArchitect
	RoleCoder     = rules.RoleCoder
	RoleReviewer  = rules.RoleReviewer
	RoleTester    = rules.RoleTester
	RoleAssistant = rules.RoleAssistant

	ScopeProjectThread = rules.ScopeProjectThread
	ScopeGlobalHome    = rules.ScopeGlobalHome

	ToolScopeProject    = rules.ToolScopeProject
	ToolScopeThread     = rules.ToolScopeThread
	ToolScopeGlobalHome = rules.ToolScopeGlobalHome
	ToolScopeBotSelf    = rules.ToolScopeBotSelf

	CapMemoryRead         = rules.CapMemoryRead
	CapMemoryPropose      = rules.CapMemoryPropose
	CapNotesRead          = rules.CapNotesRead
	CapNotesWrite         = rules.CapNotesWrite
	CapTodoRead           = rules.CapTodoRead
	CapTodoWrite          = rules.CapTodoWrite
	CapHandoverWrite      = rules.CapHandoverWrite
	CapVerificationRecord = rules.CapVerificationRecord
	CapCollabAskBot       = rules.CapCollabAskBot
	CapApprovalRequest    = rules.CapApprovalRequest
	CapBotMemoryRead      = rules.CapBotMemoryRead
	CapBotMemoryWrite     = rules.CapBotMemoryWrite
	CapBotUpdateSoul      = rules.CapBotUpdateSoul
	CapBotUpdateSkill     = rules.CapBotUpdateSkill
	CapTerminalRead       = rules.CapTerminalRead
	CapTerminalExec       = rules.CapTerminalExec
	CapBrowserRead        = rules.CapBrowserRead
	CapBrowserControl     = rules.CapBrowserControl
	CapVisualRender       = rules.CapVisualRender
	CapThreadSummarize    = rules.CapThreadSummarize
	CapThreadPause        = rules.CapThreadPause
	CapCollabPingBot      = rules.CapCollabPingBot
	CapChatDeferTask      = rules.CapChatDeferTask
	CapChatWatch          = rules.CapChatWatch
	CapPRComment          = rules.CapPRComment
	CapPMRead             = rules.CapPMRead
	CapPMWrite            = rules.CapPMWrite
	CapWorktreeDelete     = rules.CapWorktreeDelete
	CapScheduleWrite      = rules.CapScheduleWrite
	CapVoiceSpeak         = rules.CapVoiceSpeak
	CapPluginRead         = rules.CapPluginRead
	CapPluginWrite        = rules.CapPluginWrite
	CapPRMerge            = rules.CapPRMerge

	ToolSearchMemory       = rules.ToolSearchMemory
	ToolProposeMemory      = rules.ToolProposeMemory
	ToolNotesRead          = rules.ToolNotesRead
	ToolNotesWrite         = rules.ToolNotesWrite
	ToolReadTodo           = rules.ToolReadTodo
	ToolUpdateTodo         = rules.ToolUpdateTodo
	ToolAppendHandover     = rules.ToolAppendHandover
	ToolGetThreadContext   = rules.ToolGetThreadContext
	ToolRecordVerification = rules.ToolRecordVerification
	ToolAskBot             = rules.ToolAskBot
	ToolRequestApproval    = rules.ToolRequestApproval
	ToolReadBotMemory      = rules.ToolReadBotMemory
	ToolUpdateBotMemory    = rules.ToolUpdateBotMemory
	ToolUpdateSoul         = rules.ToolUpdateSoul
	ToolUpdateSkill        = rules.ToolUpdateSkill
	ToolSummarizeThread    = rules.ToolSummarizeThread
	ToolPingBot            = rules.ToolPingBot
	ToolPauseThread        = rules.ToolPauseThread
	ToolResumeThread       = rules.ToolResumeThread
	ToolDeferTask          = rules.ToolDeferTask
	ToolListDeferredTasks  = rules.ToolListDeferredTasks
	ToolCancelDeferredTask = rules.ToolCancelDeferredTask
	ToolWatch              = rules.ToolWatch
	ToolListWatchers       = rules.ToolListWatchers
	ToolCancelWatcher      = rules.ToolCancelWatcher
	ToolPRComment          = rules.ToolPRComment
	ToolPMListStories      = rules.ToolPMListStories
	ToolPMGetStory         = rules.ToolPMGetStory
	ToolPMUpdate           = rules.ToolPMUpdate
	ToolWorktreeDelete     = rules.ToolWorktreeDelete
	ToolScheduleEdit       = rules.ToolScheduleEdit
	ToolTerminalList       = rules.ToolTerminalList
	ToolTerminalRead       = rules.ToolTerminalRead
	ToolTerminalRun        = rules.ToolTerminalRun
	ToolBrowserTabs        = rules.ToolBrowserTabs
	ToolBrowserOpen        = rules.ToolBrowserOpen
	ToolBrowserNavigate    = rules.ToolBrowserNavigate
	ToolBrowserClick       = rules.ToolBrowserClick
	ToolBrowserType        = rules.ToolBrowserType
	ToolBrowserLogs        = rules.ToolBrowserLogs
	ToolBrowserScreenshot  = rules.ToolBrowserScreenshot
	ToolBrowserSnapshot    = rules.ToolBrowserSnapshot
	ToolBrowserClose       = rules.ToolBrowserClose
	ToolRenderVisual       = rules.ToolRenderVisual
	ToolSpeak              = rules.ToolSpeak
	ToolPRMerge            = rules.ToolPRMerge
)

// Roles returns all supported Conduit bot roles in canonical order.
func Roles() []Role { return rules.Roles() }

// ValidRole reports whether r is a recognized Conduit bot role.
func ValidRole(r Role) bool { return rules.ValidRole(r) }

// RolePolicy returns a defensive copy of the default capability policy for role.
func RolePolicy(r Role) (rules.RolePolicySpec, bool) { return rules.RolePolicy(r) }

// ValidScopeKind reports whether s is a recognized lease scope kind.
func ValidScopeKind(s ScopeKind) bool { return rules.ValidScopeKind(s) }

// JSON-RPC 2.0 custom server error codes for typed Conduit MCP denials.
const (
	CodeSessionRevoked     = -32001
	CodeSessionExpired     = -32002
	CodeCapabilityDenied   = -32003
	CodeCrossProjectDenied = -32004
	CodeForbiddenTool      = -32005
	CodeScopeDenied        = -32006
	CodeTurnInactive       = -32007
	CodeUnauthorized       = -32008
)

var (
	ErrSessionRevoked          = errors.New("mcp session lease has been revoked")
	ErrSessionExpired          = errors.New("mcp session lease has expired")
	ErrTurnInactive            = errors.New("no active turn bound to mcp session")
	ErrCapabilityDenied        = errors.New("mcp tool capability denied")
	ErrCrossProjectDenied      = errors.New("cross-project mcp access denied")
	ErrScopeDenied             = errors.New("mcp tool scope denied")
	ErrForbiddenTool           = errors.New("mcp tool is unconditionally forbidden")
	ErrApprovalGateUnavailable = errors.New("approval gate is not configured; refusing to execute")
	ErrServiceUnavailable      = errors.New("mcp backing service is not configured")
	ErrInvalidLease            = errors.New("invalid mcp session lease configuration")
	ErrResultTooLarge          = errors.New("mcp tool response exceeds maximum allowed size")
	ErrUnknownTool             = errors.New("unknown mcp tool")
)

// SessionIdentity groups the immutable project/thread/bot/run identity fields
// bound to one MCP session lease so consumers do not repeat them separately.
type SessionIdentity struct {
	BotID      string
	Role       Role
	ScopeKind  ScopeKind
	ProjectID  string
	ThreadID   string
	WorktreeID string
	RunID      string
	AttemptID  string
	BaseCommit string
	SessionID  string
}

// SessionLease captures the immutable identity and capability grant of one MCP
// session. It never carries the raw session token secret.
type SessionLease struct {
	ID LeaseID
	SessionIdentity
	AllowedCapabilities          []Capability
	DeniedCapabilities           []Capability
	ApprovalRequiredCapabilities []Capability
	RequireActiveTurn            bool
	CreatedAt                    time.Time
	ExpiresAt                    time.Time
}

// ApprovalRequest is the tamper-resistant request passed to an ApprovalGate port.
// Human-facing approval cards are generated strictly from ToolName and
// CanonicalArgsJSON (produced and redacted by the owner process), never from
// untrusted agent text. AgentRationale is displayed separately and labelled.
type ApprovalRequest struct {
	// ApprovalID is optional. A caller that must recognize the human decision
	// before RequestApproval returns allocates it itself.
	ApprovalID string
	LeaseID    LeaseID
	ProjectID  string
	ThreadID   string
	// ConversationID is optional: the chat that shows the card notice. Empty
	// means the group chat of ThreadID.
	ConversationID    string
	BotID             string
	ToolName          ToolName
	CanonicalArgsJSON string
	BindingHash       string
	AgentRationale    string
	// OwnerSummary replaces the generated summary of the card. It must not have
	// text of the agent.
	OwnerSummary string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// ApprovalPending is returned when an approval-gated action is queued for
// human review instead of being executed immediately.
type ApprovalPending struct {
	ApprovalID  string    `json:"approval_id"`
	Status      string    `json:"status"`
	BindingHash string    `json:"binding_hash"`
	ExpiresAt   time.Time `json:"expires_at"`
	Summary     string    `json:"summary"`
}

// ComputeApprovalBindingHash returns a deterministic SHA-256 hex digest binding
// an approval strictly to tool name, canonical redacted arguments, project,
// thread, and bot identity so an approved card cannot be replayed for a
// different action or scope.
func ComputeApprovalBindingHash(tool ToolName, canonicalArgsJSON, projectID, threadID, botID string) string {
	h := sha256.New()
	writeField := func(label, value string) {
		fmt.Fprintf(h, "%s:%d:%s\n", label, len(value), value)
	}
	writeField("tool", string(tool))
	writeField("args", canonicalArgsJSON)
	writeField("project", projectID)
	writeField("thread", threadID)
	writeField("bot", botID)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// AuditRecord captures one redacted MCP tool call for durable event journaling.
type AuditRecord struct {
	CallID             string
	LeaseID            LeaseID
	ProjectID          string
	ThreadID           string
	RunID              string
	SessionID          string
	IntentID           string
	AdapterTurnID      string
	BotID              string
	Role               Role
	ToolName           ToolName
	DecisionKind       string
	Status             string
	ErrorCode          string
	RedactedArgsText   string
	ArgsTruncated      bool
	RedactedResultText string
	ResultTruncated    bool
	RedactionCount     int
	DurationMS         int64
	OccurredAt         time.Time
}

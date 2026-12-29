// Package rules owns pure, deterministic policy rules for Conduit's internal
// MCP server and sandbox-safe stdio bridge. It performs no I/O, acquires no
// locks, and imports no parent or infrastructure packages (owner -> rules).
package rules

import (
	"crypto/subtle"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Role identifies the bot role whose capability policy governs an MCP lease.
type Role string

const (
	RoleArchitect Role = "architect"
	RoleCoder     Role = "coder"
	RoleReviewer  Role = "reviewer"
	RoleTester    Role = "tester"
	RoleAssistant Role = "assistant"
)

// Roles returns all supported Conduit bot roles in canonical order.
func Roles() []Role {
	return []Role{RoleArchitect, RoleCoder, RoleReviewer, RoleTester, RoleAssistant}
}

// ValidRole reports whether r is a recognized Conduit bot role.
func ValidRole(r Role) bool {
	return slices.Contains(Roles(), r)
}

// ScopeKind distinguishes project-thread sessions from Global Home Chat sessions.
type ScopeKind string

const (
	ScopeProjectThread ScopeKind = "project_thread"
	ScopeGlobalHome    ScopeKind = "global_home"
)

// ValidScopeKind reports whether s is a recognized lease scope kind.
func ValidScopeKind(s ScopeKind) bool {
	return s == ScopeProjectThread || s == ScopeGlobalHome
}

// ToolScope defines what session scope a tool requires.
type ToolScope string

const (
	ToolScopeProject    ToolScope = "project"
	ToolScopeThread     ToolScope = "thread"
	ToolScopeGlobalHome ToolScope = "global_home"
	ToolScopeBotSelf    ToolScope = "bot_self"
)

// Capability names one atomic permission checked by DecideMCPCall.
type Capability string

const (
	CapMemoryRead         Capability = "memory.read"
	CapMemoryPropose      Capability = "memory.propose"
	CapNotesRead          Capability = "notes.read"
	CapNotesWrite         Capability = "notes.write"
	CapTodoRead           Capability = "todo.read"
	CapTodoWrite          Capability = "todo.write"
	CapHandoverWrite      Capability = "handover.write"
	CapVerificationRecord Capability = "verification.record"
	CapCollabAskBot       Capability = "collab.ask_bot"
	CapApprovalRequest    Capability = "approval.request"
	CapBotMemoryRead      Capability = "bot_memory.read"
	CapBotMemoryWrite     Capability = "bot_memory.write"
	CapBotUpdateSoul      Capability = "bot.update_soul"
	CapBotUpdateSkill     Capability = "bot.update_skill"
	CapTerminalRead       Capability = "terminal.read"
	CapTerminalExec       Capability = "terminal.exec"
	CapBrowserRead        Capability = "browser.read"
	CapBrowserControl     Capability = "browser.control"
	CapVisualRender       Capability = "visual.render"
	CapThreadSummarize    Capability = "thread.summarize"
	CapThreadPause        Capability = "thread.pause"
	CapCollabPingBot      Capability = "collab.ping_bot"
	CapChatDeferTask      Capability = "chat.defer_task"
	CapChatWatch          Capability = "chat.watch"
	CapPRComment          Capability = "pr.comment"
	CapPMRead             Capability = "pm.read"
	CapPMWrite            Capability = "pm.write"
	CapWorktreeDelete     Capability = "worktree.delete"
	CapScheduleWrite      Capability = "schedule.write"
	CapVoiceSpeak         Capability = "voice.speak"
	// CapPluginRead and CapPluginWrite cover the tools of all plugins.
	CapPluginRead  Capability = "plugin.read"
	CapPluginWrite Capability = "plugin.write"
	// CapPRMerge is an unconditional sentinel forbidden for every bot role.
	CapPRMerge Capability = "pr.merge"
)

// ToolName identifies one Conduit MCP tool.
type ToolName string

const (
	ToolSearchMemory       ToolName = "conduit_search_memory"
	ToolProposeMemory      ToolName = "conduit_propose_memory"
	ToolNotesRead          ToolName = "conduit_notes_read"
	ToolNotesWrite         ToolName = "conduit_notes_write"
	ToolReadTodo           ToolName = "conduit_read_todo"
	ToolUpdateTodo         ToolName = "conduit_update_todo"
	ToolAppendHandover     ToolName = "conduit_append_handover"
	ToolGetThreadContext   ToolName = "conduit_get_thread_context"
	ToolRecordVerification ToolName = "conduit_record_verification"
	ToolAskBot             ToolName = "conduit_ask_bot"
	ToolRequestApproval    ToolName = "conduit_request_approval"
	ToolReadBotMemory      ToolName = "conduit_read_bot_memory"
	ToolUpdateBotMemory    ToolName = "conduit_update_bot_memory"
	ToolUpdateSoul         ToolName = "conduit_update_soul"
	ToolUpdateSkill        ToolName = "conduit_update_skill"
	ToolSummarizeThread    ToolName = "conduit_summarize_thread"
	ToolPingBot            ToolName = "conduit_ping_bot"
	ToolPauseThread        ToolName = "conduit_pause_thread"
	ToolResumeThread       ToolName = "conduit_resume_thread"
	ToolDeferTask          ToolName = "conduit_defer_task"
	ToolListDeferredTasks  ToolName = "conduit_list_deferred_tasks"
	ToolCancelDeferredTask ToolName = "conduit_cancel_deferred_task"
	ToolWatch              ToolName = "conduit_watch"
	ToolListWatchers       ToolName = "conduit_list_watchers"
	ToolCancelWatcher      ToolName = "conduit_cancel_watcher"
	ToolPRComment          ToolName = "conduit_pr_comment"
	ToolPMListStories      ToolName = "conduit_pm_list_stories"
	ToolPMGetStory         ToolName = "conduit_pm_get_story"
	ToolPMUpdate           ToolName = "conduit_pm_update"
	ToolWorktreeDelete     ToolName = "conduit_worktree_delete"
	ToolScheduleEdit       ToolName = "conduit_schedule_edit"
	ToolTerminalList       ToolName = "conduit_terminal_list"
	ToolTerminalRead       ToolName = "conduit_terminal_read"
	ToolTerminalRun        ToolName = "conduit_terminal_run"
	ToolBrowserTabs        ToolName = "conduit_browser_tabs"
	ToolBrowserOpen        ToolName = "conduit_browser_open"
	ToolBrowserNavigate    ToolName = "conduit_browser_navigate"
	ToolBrowserClick       ToolName = "conduit_browser_click"
	ToolBrowserType        ToolName = "conduit_browser_type"
	ToolBrowserLogs        ToolName = "conduit_browser_logs"
	ToolBrowserScreenshot  ToolName = "conduit_browser_screenshot"
	ToolBrowserSnapshot    ToolName = "conduit_browser_snapshot"
	ToolBrowserClose       ToolName = "conduit_browser_close"
	ToolRenderVisual       ToolName = "conduit_render_visual"
	ToolSpeak              ToolName = "conduit_speak"
	// ToolPRMerge is never registered and always hard-denied by DecideMCPCall.
	ToolPRMerge ToolName = "conduit_pr_merge"
)

// ToolSpec describes one MCP tool's metadata and policy classification.
type ToolSpec struct {
	Name               ToolName
	Description        string
	RequiredCapability Capability
	Scope              ToolScope
	RequiresApproval   bool
	Forbidden          bool
	InputSchema        json.RawMessage
}

// RolePolicySpec describes the default capabilities for one bot role.
type RolePolicySpec struct {
	Allowed          []Capability
	ApprovalRequired []Capability
}

var rolePolicies = map[Role]RolePolicySpec{
	RoleArchitect: {
		Allowed: []Capability{
			CapMemoryRead,
			CapMemoryPropose,
			CapBotMemoryRead,
			CapBotMemoryWrite,
			CapBotUpdateSoul,
			CapNotesRead,
			CapNotesWrite,
			CapTodoRead,
			CapHandoverWrite,
			CapCollabAskBot,
			CapChatWatch,
			CapApprovalRequest,
			CapTerminalRead,
			CapBrowserRead,
			CapBrowserControl,
			CapVisualRender,
			CapVoiceSpeak,
			CapPMRead,
			CapPluginRead,
		},
	},
	RoleCoder: {
		Allowed: []Capability{
			CapMemoryRead,
			CapMemoryPropose,
			CapBotMemoryRead,
			CapBotMemoryWrite,
			CapBotUpdateSoul,
			CapNotesRead,
			CapNotesWrite,
			CapTodoRead,
			CapTodoWrite,
			CapHandoverWrite,
			CapVerificationRecord,
			CapCollabAskBot,
			CapChatWatch,
			CapApprovalRequest,
			CapTerminalRead,
			CapTerminalExec,
			CapBrowserRead,
			CapBrowserControl,
			CapVisualRender,
			CapVoiceSpeak,
			CapPMRead,
			CapPluginRead,
			CapPluginWrite,
		},
		ApprovalRequired: []Capability{
			CapPluginWrite,
			CapTerminalExec,
		},
	},
	RoleReviewer: {
		Allowed: []Capability{
			CapMemoryRead,
			CapMemoryPropose,
			CapBotMemoryRead,
			CapBotMemoryWrite,
			CapBotUpdateSoul,
			CapNotesRead,
			CapTodoRead,
			CapHandoverWrite,
			CapVerificationRecord,
			CapCollabAskBot,
			CapChatWatch,
			CapApprovalRequest,
			CapTerminalRead,
			CapBrowserRead,
			CapBrowserControl,
			CapVisualRender,
			CapVoiceSpeak,
			CapPMRead,
			CapPluginRead,
			CapPRComment,
		},
		ApprovalRequired: []Capability{
			CapPRComment,
		},
	},
	RoleTester: {
		Allowed: []Capability{
			CapMemoryRead,
			CapMemoryPropose,
			CapBotMemoryRead,
			CapBotMemoryWrite,
			CapBotUpdateSoul,
			CapNotesRead,
			CapTodoRead,
			CapTodoWrite,
			CapHandoverWrite,
			CapVerificationRecord,
			CapCollabAskBot,
			CapChatWatch,
			CapApprovalRequest,
			CapTerminalRead,
			CapTerminalExec,
			CapBrowserRead,
			CapBrowserControl,
			CapVisualRender,
			CapVoiceSpeak,
			CapPMRead,
			CapPluginRead,
			CapPluginWrite,
		},
		ApprovalRequired: []Capability{
			CapPluginWrite,
			CapTerminalExec,
		},
	},
	RoleAssistant: {
		Allowed: []Capability{
			CapMemoryRead,
			CapMemoryPropose,
			CapBotMemoryRead,
			CapBotMemoryWrite,
			CapBotUpdateSoul,
			CapNotesRead,
			CapNotesWrite,
			CapTodoRead,
			CapTodoWrite,
			CapHandoverWrite,
			CapCollabAskBot,
			CapCollabPingBot,
			CapThreadSummarize,
			CapThreadPause,
			CapChatDeferTask,
			CapChatWatch,
			CapApprovalRequest,
			CapTerminalRead,
			CapBrowserRead,
			CapBrowserControl,
			CapVisualRender,
			CapVoiceSpeak,
			CapPRComment,
			CapPMRead,
			CapPluginRead,
			CapPluginWrite,
			CapPMWrite,
			CapWorktreeDelete,
			CapScheduleWrite,
		},
		ApprovalRequired: []Capability{
			CapPluginWrite,
			CapPRComment,
			CapPMWrite,
			CapWorktreeDelete,
			CapScheduleWrite,
		},
	},
}

// RolePolicy returns a defensive copy of the default capability policy for role.
// Unknown or empty roles return ok=false. CapPRMerge is never included.
func RolePolicy(role Role) (RolePolicySpec, bool) {
	spec, ok := rolePolicies[role]
	if !ok {
		return RolePolicySpec{}, false
	}
	return RolePolicySpec{
		Allowed:          slices.Clone(spec.Allowed),
		ApprovalRequired: slices.Clone(spec.ApprovalRequired),
	}, true
}

// GlobalHomeCapabilities returns the additional capabilities granted only in a
// Global Home Chat session (never in project-thread sessions).
func GlobalHomeCapabilities() []Capability {
	return []Capability{CapBotUpdateSoul, CapBotUpdateSkill}
}

// CallDecisionKind classifies the outcome of DecideMCPCall.
type CallDecisionKind string

const (
	CallAllowed            CallDecisionKind = "allowed"
	CallApprovalRequired   CallDecisionKind = "approval_required"
	CallInvalidFacts       CallDecisionKind = "invalid_facts"
	CallSessionRevoked     CallDecisionKind = "session_revoked"
	CallSessionExpired     CallDecisionKind = "session_expired"
	CallTurnInactive       CallDecisionKind = "turn_inactive"
	CallForbiddenTool      CallDecisionKind = "forbidden_tool"
	CallCrossProjectDenied CallDecisionKind = "cross_project_denied"
	CallScopeDenied        CallDecisionKind = "scope_denied"
	CallCapabilityDenied   CallDecisionKind = "capability_denied"
)

// MCPCallFacts holds all explicit inputs needed to authorize one MCP tool call.
type MCPCallFacts struct {
	Now                               time.Time
	Tool                              ToolSpec
	LeaseFound                        bool
	LeaseRevoked                      bool
	LeaseExpiresAt                    time.Time
	LeaseRole                         Role
	LeaseScopeKind                    ScopeKind
	LeaseProjectID                    string
	LeaseThreadID                     string
	LeaseWorktreeID                   string
	LeaseAllowedCapabilities          []Capability
	LeaseDeniedCapabilities           []Capability
	LeaseApprovalRequiredCapabilities []Capability
	RequireActiveTurn                 bool
	ActiveIntentID                    string
	RequestedProjectID                string
	RequestedThreadID                 string
	RequestedWorktreeID               string
}

// MCPCallDecision is the typed result of DecideMCPCall.
type MCPCallDecision struct {
	Kind   CallDecisionKind
	Code   string
	Reason string
}

// DecideMCPCall evaluates whether a session lease may invoke Tool at Now.
func DecideMCPCall(f MCPCallFacts) MCPCallDecision {
	if f.Now.IsZero() || f.Tool.Name == "" {
		return MCPCallDecision{
			Kind:   CallInvalidFacts,
			Code:   "invalid_request",
			Reason: "timestamp and tool name are required",
		}
	}
	if !f.LeaseFound || f.LeaseRevoked {
		return MCPCallDecision{
			Kind:   CallSessionRevoked,
			Code:   "session_revoked",
			Reason: "mcp session lease is unknown or has been revoked",
		}
	}
	if f.LeaseExpiresAt.IsZero() || f.Now.After(f.LeaseExpiresAt) {
		return MCPCallDecision{
			Kind:   CallSessionExpired,
			Code:   "session_expired",
			Reason: "mcp session lease has exceeded its time ceiling",
		}
	}
	if !ValidRole(f.LeaseRole) || !ValidScopeKind(f.LeaseScopeKind) {
		return MCPCallDecision{
			Kind:   CallInvalidFacts,
			Code:   "invalid_lease",
			Reason: "mcp session lease has unknown role or scope kind",
		}
	}
	if f.RequireActiveTurn && strings.TrimSpace(f.ActiveIntentID) == "" {
		return MCPCallDecision{
			Kind:   CallTurnInactive,
			Code:   "turn_inactive",
			Reason: "no active turn is bound to this mcp session",
		}
	}
	if isForbiddenTool(f.Tool) {
		return MCPCallDecision{
			Kind:   CallForbiddenTool,
			Code:   "forbidden_tool",
			Reason: "PR merge is unconditionally forbidden for all bots and remains a human-only UI action",
		}
	}
	if f.Tool.RequiredCapability == "" {
		return MCPCallDecision{
			Kind:   CallInvalidFacts,
			Code:   "invalid_tool",
			Reason: "tool descriptor is missing required capability",
		}
	}
	if decision, denied := checkToolScope(f.Tool.Scope, f.LeaseScopeKind, f.LeaseProjectID, f.LeaseThreadID, f.LeaseWorktreeID, f.RequestedProjectID, f.RequestedThreadID, f.RequestedWorktreeID); denied {
		return decision
	}
	if f.LeaseRole == RoleAssistant && f.Tool.RequiredCapability == CapTerminalExec {
		return MCPCallDecision{
			Kind:   CallCapabilityDenied,
			Code:   "capability_denied",
			Reason: "assistant role cannot execute terminal or direct code-editing commands",
		}
	}
	if slices.Contains(f.LeaseDeniedCapabilities, f.Tool.RequiredCapability) ||
		!slices.Contains(f.LeaseAllowedCapabilities, f.Tool.RequiredCapability) {
		return MCPCallDecision{
			Kind:   CallCapabilityDenied,
			Code:   "capability_denied",
			Reason: "session lease does not grant required capability " + string(f.Tool.RequiredCapability),
		}
	}
	if f.Tool.RequiredCapability != CapApprovalRequest &&
		(f.Tool.RequiresApproval || slices.Contains(f.LeaseApprovalRequiredCapabilities, f.Tool.RequiredCapability)) {
		return MCPCallDecision{
			Kind:   CallApprovalRequired,
			Code:   "pending_approval",
			Reason: "tool requires human approval before executing external side effects",
		}
	}
	return MCPCallDecision{
		Kind:   CallAllowed,
		Code:   "allowed",
		Reason: "mcp tool call authorized by lease policy",
	}
}

func isForbiddenTool(t ToolSpec) bool {
	return t.Forbidden || t.RequiredCapability == CapPRMerge || t.Name == ToolPRMerge
}

// checkToolScope is shared by DecideMCPCall and DecideToolVisibility so scope
// isolation rules have a single owner.
func checkToolScope(toolScope ToolScope, leaseScope ScopeKind, leaseProject, leaseThread, leaseWorktree, reqProject, reqThread, reqWorktree string) (MCPCallDecision, bool) {
	switch toolScope {
	case ToolScopeGlobalHome:
		if leaseScope != ScopeGlobalHome {
			return MCPCallDecision{
				Kind:   CallScopeDenied,
				Code:   "scope_denied",
				Reason: "tool is only available in Global Home Chat sessions",
			}, true
		}
		return MCPCallDecision{}, false

	case ToolScopeBotSelf:
		if leaseScope != ScopeGlobalHome && leaseScope != ScopeProjectThread {
			return MCPCallDecision{
				Kind:   CallScopeDenied,
				Code:   "scope_denied",
				Reason: "bot-self tool requires a valid project_thread or global_home lease",
			}, true
		}
		if rp := strings.TrimSpace(reqProject); rp != "" {
			if leaseScope != ScopeProjectThread || strings.TrimSpace(leaseProject) == "" || rp != leaseProject {
				return MCPCallDecision{
					Kind:   CallCrossProjectDenied,
					Code:   "cross_project_denied",
					Reason: "requested project does not match the session lease project",
				}, true
			}
		}
		return MCPCallDecision{}, false

	case ToolScopeProject, ToolScopeThread:
		if leaseScope != ScopeProjectThread || strings.TrimSpace(leaseProject) == "" {
			return MCPCallDecision{
				Kind:   CallCrossProjectDenied,
				Code:   "cross_project_denied",
				Reason: "project-scoped tool cannot be invoked without a bound project lease",
			}, true
		}
		if rp := strings.TrimSpace(reqProject); rp != "" && rp != leaseProject {
			return MCPCallDecision{
				Kind:   CallCrossProjectDenied,
				Code:   "cross_project_denied",
				Reason: "requested project does not match the session lease project",
			}, true
		}
		if toolScope == ToolScopeThread {
			if strings.TrimSpace(leaseThread) == "" {
				return MCPCallDecision{
					Kind:   CallScopeDenied,
					Code:   "scope_denied",
					Reason: "thread-scoped tool requires a bound thread in the session lease",
				}, true
			}
			if rt := strings.TrimSpace(reqThread); rt != "" && rt != leaseThread {
				return MCPCallDecision{
					Kind:   CallScopeDenied,
					Code:   "scope_denied",
					Reason: "requested thread does not match the session lease thread",
				}, true
			}
		} else if rt := strings.TrimSpace(reqThread); rt != "" && leaseThread != "" && rt != leaseThread {
			return MCPCallDecision{
				Kind:   CallScopeDenied,
				Code:   "scope_denied",
				Reason: "requested thread does not match the session lease thread",
			}, true
		}
		if rwt := strings.TrimSpace(reqWorktree); rwt != "" && leaseWorktree != "" && rwt != leaseWorktree {
			return MCPCallDecision{
				Kind:   CallScopeDenied,
				Code:   "scope_denied",
				Reason: "requested worktree does not match the session lease worktree",
			}, true
		}
		return MCPCallDecision{}, false

	default:
		return MCPCallDecision{
			Kind:   CallInvalidFacts,
			Code:   "invalid_tool",
			Reason: "tool descriptor has unknown scope",
		}, true
	}
}

// ToolVisibilityKind classifies whether a tool is advertised in tools/list.
type ToolVisibilityKind string

const (
	VisibilityShown  ToolVisibilityKind = "shown"
	VisibilityHidden ToolVisibilityKind = "hidden"
)

// ToolVisibilityFacts holds inputs for DecideToolVisibility.
type ToolVisibilityFacts struct {
	Tool                     ToolSpec
	PortAvailable            bool
	LeaseScopeKind           ScopeKind
	LeaseProjectID           string
	LeaseThreadID            string
	LeaseAllowedCapabilities []Capability
	LeaseDeniedCapabilities  []Capability
}

// ToolVisibilityDecision is the typed result of DecideToolVisibility.
type ToolVisibilityDecision struct {
	Kind   ToolVisibilityKind
	Reason string
}

// DecideToolVisibility filters tools/list to the least-privilege set that is
// both permitted by the lease and backed by a configured runtime port.
func DecideToolVisibility(f ToolVisibilityFacts) ToolVisibilityDecision {
	if isForbiddenTool(f.Tool) {
		return ToolVisibilityDecision{Kind: VisibilityHidden, Reason: "forbidden tools are never advertised"}
	}
	if !f.PortAvailable {
		return ToolVisibilityDecision{Kind: VisibilityHidden, Reason: "backing port is not configured"}
	}
	if f.Tool.RequiredCapability == "" {
		return ToolVisibilityDecision{Kind: VisibilityHidden, Reason: "missing required capability"}
	}
	if slices.Contains(f.LeaseDeniedCapabilities, f.Tool.RequiredCapability) ||
		!slices.Contains(f.LeaseAllowedCapabilities, f.Tool.RequiredCapability) {
		return ToolVisibilityDecision{Kind: VisibilityHidden, Reason: "capability not granted to lease"}
	}
	if dec, denied := checkToolScope(f.Tool.Scope, f.LeaseScopeKind, f.LeaseProjectID, f.LeaseThreadID, "", "", "", ""); denied {
		return ToolVisibilityDecision{Kind: VisibilityHidden, Reason: dec.Reason}
	}
	return ToolVisibilityDecision{Kind: VisibilityShown, Reason: "tool is permitted and backed"}
}

// SessionAuthKind classifies the outcome of DecideSessionAuth.
type SessionAuthKind string

const (
	SessionAuthAllowed        SessionAuthKind = "allowed"
	SessionAuthRevoked        SessionAuthKind = "session_revoked"
	SessionAuthExpired        SessionAuthKind = "session_expired"
	SessionAuthPeerDenied     SessionAuthKind = "peer_denied"
	SessionAuthTokenMismatch  SessionAuthKind = "unauthorized"
	SessionAuthCapacityDenied SessionAuthKind = "connection_limit_reached"
)

// SessionAuthFacts holds all inputs for authenticating a bridge connection.
type SessionAuthFacts struct {
	LeaseFound        bool
	LeaseRevoked      bool
	Now               time.Time
	LeaseExpiresAt    time.Time
	PeerUIDVerified   bool
	PeerUIDMatches    bool
	PeerPIDRequired   bool
	PeerPIDAuthorized bool
	ExpectedToken     string
	PresentedToken    string
	ActiveAuthConns   int
	MaxAuthConns      int
}

// SessionAuthDecision is the typed result of DecideSessionAuth.
type SessionAuthDecision struct {
	Kind   SessionAuthKind
	Reason string
}

// DecideSessionAuth validates one incoming bridge connection handshake using
// kernel peer identity and constant-time token comparison.
func DecideSessionAuth(f SessionAuthFacts) SessionAuthDecision {
	if !f.LeaseFound || f.LeaseRevoked {
		return SessionAuthDecision{Kind: SessionAuthRevoked, Reason: "mcp session lease is unknown or revoked"}
	}
	if f.Now.IsZero() || f.LeaseExpiresAt.IsZero() || f.Now.After(f.LeaseExpiresAt) {
		return SessionAuthDecision{Kind: SessionAuthExpired, Reason: "mcp session lease has expired"}
	}
	if !f.PeerUIDVerified || !f.PeerUIDMatches {
		return SessionAuthDecision{Kind: SessionAuthPeerDenied, Reason: "peer UID does not match lease owner"}
	}
	if f.PeerPIDRequired && !f.PeerPIDAuthorized {
		return SessionAuthDecision{Kind: SessionAuthPeerDenied, Reason: "peer PID is not a verified descendant of the session harness process"}
	}
	if f.ExpectedToken == "" || f.PresentedToken == "" ||
		subtle.ConstantTimeCompare([]byte(f.ExpectedToken), []byte(f.PresentedToken)) != 1 {
		return SessionAuthDecision{Kind: SessionAuthTokenMismatch, Reason: "presented session token is invalid"}
	}
	if f.MaxAuthConns > 0 && f.ActiveAuthConns >= f.MaxAuthConns {
		return SessionAuthDecision{Kind: SessionAuthCapacityDenied, Reason: "maximum authenticated connections for session reached"}
	}
	return SessionAuthDecision{Kind: SessionAuthAllowed, Reason: "bridge connection authenticated"}
}

// BridgeConfigKind classifies DecideBridgeConfig.
type BridgeConfigKind string

const (
	BridgeConfigValid   BridgeConfigKind = "valid"
	BridgeConfigInvalid BridgeConfigKind = "invalid"
)

// BridgeConfigFacts holds startup inputs for `conduit mcp-bridge`.
type BridgeConfigFacts struct {
	SocketPath string
	OwnerPID   int
	TokenEnv   string
	TokenValue string
}

// BridgeConfigDecision is the typed result of DecideBridgeConfig.
type BridgeConfigDecision struct {
	Kind   BridgeConfigKind
	Reason string
}

// DecideBridgeConfig validates `conduit mcp-bridge` flags and environment.
func DecideBridgeConfig(f BridgeConfigFacts) BridgeConfigDecision {
	if strings.TrimSpace(f.SocketPath) == "" {
		return BridgeConfigDecision{Kind: BridgeConfigInvalid, Reason: "--socket is required"}
	}
	if f.OwnerPID <= 0 {
		return BridgeConfigDecision{Kind: BridgeConfigInvalid, Reason: "--owner-pid must be a positive process id"}
	}
	if strings.TrimSpace(f.TokenEnv) == "" {
		return BridgeConfigDecision{Kind: BridgeConfigInvalid, Reason: "--token-env must not be empty"}
	}
	if strings.TrimSpace(f.TokenValue) == "" {
		return BridgeConfigDecision{Kind: BridgeConfigInvalid, Reason: "mcp session token environment variable is empty"}
	}
	return BridgeConfigDecision{Kind: BridgeConfigValid, Reason: "bridge configuration is valid"}
}

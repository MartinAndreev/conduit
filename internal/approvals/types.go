// Package approvals owns Conduit's durable approval card models, owner-generated
// card summaries, notification feed types, pluggable action executor registry,
// and consumer-side persistence ports. It performs no database or network I/O
// and depends strictly inward on internal/approvals/rules.
package approvals

import (
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/approvals/rules"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
)

const (
	MaxIdentityBytes   = rules.MaxIdentityBytes
	MaxSummaryBytes    = rules.MaxSummaryBytes
	MaxArgsJSONBytes   = rules.MaxArgsJSONBytes
	MaxResultJSONBytes = rules.MaxResultJSONBytes
	MaxTitleBytes      = rules.MaxTitleBytes
	MaxBodyBytes       = rules.MaxBodyBytes
	DefaultApprovalTTL = rules.DefaultApprovalTTL
	MaxApprovalTTL     = rules.MaxApprovalTTL
)

type (
	Status                 = rules.Status
	ResolutionAction       = rules.ResolutionAction
	NotificationKind       = rules.NotificationKind
	NotificationSeverity   = rules.NotificationSeverity
	CreationDecisionKind   = rules.CreationDecisionKind
	CreationDecision       = rules.ApprovalCreationDecision
	ResolutionDecisionKind = rules.ResolutionDecisionKind
	ResolutionDecision     = rules.ApprovalResolutionDecision
)

const (
	StatusPending              = rules.StatusPending
	StatusExecuting            = rules.StatusExecuting
	StatusExecuted             = rules.StatusExecuted
	StatusFailed               = rules.StatusFailed
	StatusConnectorUnavailable = rules.StatusConnectorUnavailable
	StatusDismissed            = rules.StatusDismissed
	StatusExpired              = rules.StatusExpired

	ActionApprove = rules.ActionApprove
	ActionDismiss = rules.ActionDismiss

	NotificationApprovalPending       = rules.NotificationApprovalPending
	NotificationApprovalResolved      = rules.NotificationApprovalResolved
	NotificationDeferredTaskTriggered = rules.NotificationDeferredTaskTriggered
	NotificationDeferredTaskFailed    = rules.NotificationDeferredTaskFailed
	NotificationThreadPaused          = rules.NotificationThreadPaused

	SeverityInfo           = rules.SeverityInfo
	SeverityWarning        = rules.SeverityWarning
	SeverityActionRequired = rules.SeverityActionRequired
)

func Statuses() []Status                             { return rules.Statuses() }
func ValidStatus(s Status) bool                      { return rules.ValidStatus(s) }
func NotificationKinds() []NotificationKind          { return rules.NotificationKinds() }
func NotificationSeverities() []NotificationSeverity { return rules.NotificationSeverities() }

var (
	ErrInvalidRequest       = errors.New("approvals: invalid request")
	ErrNotFound             = errors.New("approvals: not found")
	ErrForbiddenTool        = errors.New("approvals: forbidden tool cannot be requested for approval")
	ErrExpired              = errors.New("approvals: approval card has expired")
	ErrConflict             = errors.New("approvals: approval card state conflict")
	ErrBindingMismatch      = errors.New("approvals: approval binding hash mismatch")
	ErrConnectorUnavailable = errors.New("approvals: no external connector registered for this tool")
)

// ApprovalCard is one durable, hash-bound 1-click approval card persisted in Turso.
type ApprovalCard struct {
	ID                     string             `json:"id"`
	LeaseID                string             `json:"lease_id,omitempty"`
	ProjectID              string             `json:"project_id"`
	ThreadID               string             `json:"thread_id,omitempty"`
	ConversationID         string             `json:"conversation_id,omitempty"`
	ChatMessageID          string             `json:"chat_message_id,omitempty"`
	BotID                  string             `json:"bot_id"`
	ToolName               domainmcp.ToolName `json:"tool_name"`
	CanonicalArgsJSON      string             `json:"canonical_args_json"`
	BindingHash            string             `json:"binding_hash"`
	Summary                string             `json:"summary"`
	AgentRationale         string             `json:"agent_rationale,omitempty"`
	Status                 Status             `json:"status"`
	DecidedBy              string             `json:"decided_by,omitempty"`
	DecidedAt              *time.Time         `json:"decided_at,omitempty"`
	DismissReason          string             `json:"dismiss_reason,omitempty"`
	ExecutionResultJSON    string             `json:"execution_result_json,omitempty"`
	ErrorCode              string             `json:"error_code,omitempty"`
	ErrorMessage           string             `json:"error_message,omitempty"`
	IdempotencyKey         string             `json:"idempotency_key,omitempty"`
	RedactionPolicyVersion string             `json:"redaction_policy_version"`
	Version                int64              `json:"version"`
	CreatedAt              time.Time          `json:"created_at"`
	UpdatedAt              time.Time          `json:"updated_at"`
	ExpiresAt              time.Time          `json:"expires_at"`
	ExecutedAt             *time.Time         `json:"executed_at,omitempty"`
}

// Notification is one durable item in the Conduit Notifications inbox.
type Notification struct {
	ID             string               `json:"id"`
	ProjectID      string               `json:"project_id,omitempty"`
	ThreadID       string               `json:"thread_id,omitempty"`
	ConversationID string               `json:"conversation_id,omitempty"`
	Kind           NotificationKind     `json:"kind"`
	Severity       NotificationSeverity `json:"severity"`
	Title          string               `json:"title"`
	Body           string               `json:"body"`
	ApprovalID     string               `json:"approval_id,omitempty"`
	DeferredTaskID string               `json:"deferred_task_id,omitempty"`
	ReadAt         *time.Time           `json:"read_at,omitempty"`
	DismissedAt    *time.Time           `json:"dismissed_at,omitempty"`
	CreatedAt      time.Time            `json:"created_at"`
}

// ApprovalFilter queries durable approval cards for chat recovery or the
// Notifications / Approvals panel.
type ApprovalFilter struct {
	ProjectID string
	ThreadID  string
	Statuses  []Status
	Limit     int
}

// NotificationFilter queries durable notifications.
type NotificationFilter struct {
	ProjectID  string
	ThreadID   string
	UnreadOnly bool
	IncludeDismissed bool
	Kinds      []NotificationKind
	Limit      int
}

// ActionExecutionResult is returned by an ActionExecutor after executing an
// approved external side effect.
type ActionExecutionResult struct {
	OutputJSON string `json:"output_json,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

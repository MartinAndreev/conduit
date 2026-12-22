// Package assistant owns Conduit's @assistant personal orchestrator domain
// types (deferred chat tasks, thread summary snapshots, and consumer-side
// persistence/orchestration ports). It performs no I/O and depends strictly
// inward on internal/assistant/rules.
package assistant

import (
	"errors"
	"time"

	"github.com/MartinAndreev/conduit/internal/assistant/rules"
	"github.com/MartinAndreev/conduit/internal/bots"
)

const (
	MaxIdentityBytes         = rules.MaxIdentityBytes
	MaxPromptBytes           = rules.MaxPromptBytes
	MaxReasonBytes           = rules.MaxReasonBytes
	MaxPendingTasksPerThread = rules.MaxPendingTasksPerThread
	MaxDeferHorizon          = rules.MaxDeferHorizon
)

type (
	TriggerKind             = rules.TriggerKind
	TaskStatus              = rules.TaskStatus
	ActorKind               = rules.ActorKind
	DeferDecisionKind       = rules.DeferDecisionKind
	DeferTaskDecision       = rules.DeferTaskDecision
	TriggerDecisionKind     = rules.TriggerDecisionKind
	DeferredTriggerDecision = rules.DeferredTriggerDecision
	CancelDecisionKind      = rules.CancelDecisionKind
	CancelTaskDecision      = rules.CancelTaskDecision
)

const (
	TriggerAfterBotTurn = rules.TriggerAfterBotTurn
	TriggerAtTime       = rules.TriggerAtTime

	StatusPending       = rules.StatusPending
	StatusWaitingResume = rules.StatusWaitingResume
	StatusRunning       = rules.StatusRunning
	StatusCompleted     = rules.StatusCompleted
	StatusFailed        = rules.StatusFailed
	StatusCancelled     = rules.StatusCancelled

	ActorHuman = rules.ActorHuman
	ActorBot   = rules.ActorBot
)

func TriggerKinds() []TriggerKind { return rules.TriggerKinds() }
func TaskStatuses() []TaskStatus  { return rules.TaskStatuses() }

var (
	ErrInvalidRequest = errors.New("assistant: invalid request")
	ErrNotFound       = errors.New("assistant: not found")
	ErrConflict       = errors.New("assistant: deferred task state conflict")
	ErrLimitReached   = errors.New("assistant: deferred task limit reached for thread")
)

// DeferredTask is one durable deferred chat instruction persisted in Turso
// (e.g. "after @coder finishes, run @reviewer" or a one-shot delayed prompt).
type DeferredTask struct {
	ID                     string      `json:"id"`
	ProjectID              string      `json:"project_id"`
	ThreadID               string      `json:"thread_id"`
	ConversationID         string      `json:"conversation_id,omitempty"`
	RequestedByActor       ActorKind   `json:"requested_by_actor"`
	RequestedByID          string      `json:"requested_by_id"`
	TriggerKind            TriggerKind `json:"trigger_kind"`
	TriggerBotID           bots.BotID  `json:"trigger_bot_id,omitempty"`
	RunAt                  *time.Time  `json:"run_at,omitempty"`
	TargetBotID            bots.BotID  `json:"target_bot_id"`
	Prompt                 string      `json:"prompt"`
	Status                 TaskStatus  `json:"status"`
	StatusReason           string      `json:"status_reason,omitempty"`
	TriggeredAt            *time.Time  `json:"triggered_at,omitempty"`
	CompletedAt            *time.Time  `json:"completed_at,omitempty"`
	ResultMessageID        string      `json:"result_message_id,omitempty"`
	RedactionPolicyVersion string      `json:"redaction_policy_version"`
	Version                int64       `json:"version"`
	CreatedAt              time.Time   `json:"created_at"`
	UpdatedAt              time.Time   `json:"updated_at"`
}

// DeferredTaskFilter queries durable deferred chat tasks.
type DeferredTaskFilter struct {
	ProjectID    string
	ThreadID     string
	Statuses     []TaskStatus
	TriggerKind  TriggerKind
	TriggerBotID bots.BotID
	DueBefore    *time.Time
	Limit        int
}

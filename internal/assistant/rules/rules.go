// Package rules owns pure, deterministic business rules for @assistant's
// deferred chat tasks ("after @coder finishes, run @reviewer" and one-shot
// time-delayed tasks). It performs no I/O, acquires no locks, and imports no
// parent or infrastructure packages (owner -> rules).
package rules

import (
	"slices"
	"strings"
	"time"

	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
)

// Domain bounds shared with Turso schema v6 CHECK constraints.
const (
	MaxIdentityBytes         = 256
	MaxPromptBytes           = 16 * 1024
	MaxReasonBytes           = 4096
	MaxPendingTasksPerThread = 20
	MaxDeferHorizon          = 30 * 24 * time.Hour
)

// TriggerKind classifies when a deferred chat task becomes eligible to fire.
type TriggerKind string

const (
	TriggerAfterBotTurn TriggerKind = "after_bot_turn"
	TriggerAtTime       TriggerKind = "at_time"
)

// TriggerKinds returns all supported deferred task trigger kinds.
func TriggerKinds() []TriggerKind {
	return []TriggerKind{TriggerAfterBotTurn, TriggerAtTime}
}

// ValidTriggerKind reports whether k is a supported trigger kind.
func ValidTriggerKind(k TriggerKind) bool {
	return slices.Contains(TriggerKinds(), k)
}

// TaskStatus describes the durable lifecycle state of one deferred chat task.
type TaskStatus string

const (
	StatusPending       TaskStatus = "pending"
	StatusWaitingResume TaskStatus = "waiting_resume"
	StatusRunning       TaskStatus = "running"
	StatusCompleted     TaskStatus = "completed"
	StatusFailed        TaskStatus = "failed"
	StatusCancelled     TaskStatus = "cancelled"
)

// TaskStatuses returns all supported deferred task statuses in canonical order.
func TaskStatuses() []TaskStatus {
	return []TaskStatus{
		StatusPending,
		StatusWaitingResume,
		StatusRunning,
		StatusCompleted,
		StatusFailed,
		StatusCancelled,
	}
}

// ValidTaskStatus reports whether s is a supported deferred task status.
func ValidTaskStatus(s TaskStatus) bool {
	return slices.Contains(TaskStatuses(), s)
}

// ActorKind identifies who created a deferred task.
type ActorKind string

const (
	ActorHuman ActorKind = "human"
	ActorBot   ActorKind = "bot"
)

// ValidActorKind reports whether a is a valid creator actor kind.
func ValidActorKind(a ActorKind) bool {
	return a == ActorHuman || a == ActorBot
}

// DeferDecisionKind classifies DecideDeferTask.
type DeferDecisionKind string

const (
	DeferAllowed      DeferDecisionKind = "allowed"
	DeferLimitReached DeferDecisionKind = "limit_reached"
	DeferInvalidFacts DeferDecisionKind = "invalid_facts"
)

// DeferTaskFacts holds all inputs needed to validate creating a deferred task.
type DeferTaskFacts struct {
	Now                 time.Time
	ProjectID           string
	ThreadID            string
	RequestedByActor    ActorKind
	RequestedByID       string
	TriggerKind         TriggerKind
	TriggerBotID        string
	RunAt               *time.Time
	TargetBotID         string
	Prompt              string
	CurrentPendingCount int
}

// DeferTaskDecision is the typed result of DecideDeferTask.
type DeferTaskDecision struct {
	Kind         DeferDecisionKind
	Reason       string
	TriggerBotID botsrules.BotID
	TargetBotID  botsrules.BotID
}

// DecideDeferTask validates creating one deferred chat task for a project thread.
func DecideDeferTask(f DeferTaskFacts) DeferTaskDecision {
	if f.Now.IsZero() {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "timestamp is required"}
	}
	if strings.TrimSpace(f.ProjectID) == "" || len(f.ProjectID) > MaxIdentityBytes {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "project_id must be 1..256 bytes"}
	}
	if strings.TrimSpace(f.ThreadID) == "" || len(f.ThreadID) > MaxIdentityBytes {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "thread_id must be 1..256 bytes"}
	}
	if !ValidActorKind(f.RequestedByActor) || strings.TrimSpace(f.RequestedByID) == "" || len(f.RequestedByID) > MaxIdentityBytes {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "valid requested_by actor and id are required"}
	}
	targetBot, ok := botsrules.NormalizeBotID(f.TargetBotID)
	if !ok {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "valid target_bot_id is required"}
	}
	prompt := strings.TrimSpace(f.Prompt)
	if prompt == "" || len(prompt) > MaxPromptBytes {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "prompt must be 1..16384 bytes"}
	}
	if !ValidTriggerKind(f.TriggerKind) {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "trigger_kind must be after_bot_turn or at_time"}
	}

	var triggerBot botsrules.BotID
	switch f.TriggerKind {
	case TriggerAfterBotTurn:
		tb, ok := botsrules.NormalizeBotID(f.TriggerBotID)
		if !ok {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "after_bot_turn requires a valid trigger_bot_id"}
		}
		if tb == targetBot {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "trigger_bot_id and target_bot_id must differ to prevent self-trigger loops"}
		}
		if f.RunAt != nil {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "run_at must not be set for after_bot_turn tasks"}
		}
		triggerBot = tb
	case TriggerAtTime:
		if strings.TrimSpace(f.TriggerBotID) != "" {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "trigger_bot_id must not be set for at_time tasks"}
		}
		if f.RunAt == nil || f.RunAt.IsZero() {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "at_time requires a non-zero run_at timestamp"}
		}
		if f.RunAt.Before(f.Now) {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "run_at must not be in the past"}
		}
		if f.RunAt.Sub(f.Now) > MaxDeferHorizon {
			return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "run_at exceeds maximum 30-day deferral horizon"}
		}
	}

	if f.CurrentPendingCount < 0 {
		return DeferTaskDecision{Kind: DeferInvalidFacts, Reason: "pending task count must not be negative"}
	}
	if f.CurrentPendingCount >= MaxPendingTasksPerThread {
		return DeferTaskDecision{Kind: DeferLimitReached, Reason: "maximum pending deferred tasks per thread reached"}
	}

	return DeferTaskDecision{
		Kind:         DeferAllowed,
		Reason:       "deferred chat task accepted",
		TriggerBotID: triggerBot,
		TargetBotID:  targetBot,
	}
}

// TriggerDecisionKind classifies DecideDeferredTrigger.
type TriggerDecisionKind string

const (
	TriggerDispatchNow        TriggerDecisionKind = "dispatch_now"
	TriggerHoldPaused         TriggerDecisionKind = "hold_paused"
	TriggerCancelOnBotFailure TriggerDecisionKind = "cancel_on_bot_failure"
	TriggerNotMatched         TriggerDecisionKind = "not_matched"
	TriggerInvalidFacts       TriggerDecisionKind = "invalid_facts"
)

// DeferredTriggerFacts holds all inputs needed to evaluate whether a stored
// deferred task should fire, hold for resume, or cancel on trigger failure.
type DeferredTriggerFacts struct {
	Now             time.Time
	TaskStatus      TaskStatus
	TriggerKind     TriggerKind
	TriggerBotID    botsrules.BotID
	RunAt           *time.Time
	EventBotID      botsrules.BotID
	EventBotSuccess bool
	EventIsBotTurn  bool
	EventIsResume   bool
	ThreadPaused    bool
	GlobalPaused    bool
}

// DeferredTriggerDecision is the typed outcome of DecideDeferredTrigger.
type DeferredTriggerDecision struct {
	Kind   TriggerDecisionKind
	Reason string
}

// DecideDeferredTrigger deterministically evaluates one deferred task against
// a bot-turn completion, time tick, or thread/global resume event.
func DecideDeferredTrigger(f DeferredTriggerFacts) DeferredTriggerDecision {
	if f.Now.IsZero() || !ValidTaskStatus(f.TaskStatus) || !ValidTriggerKind(f.TriggerKind) {
		return DeferredTriggerDecision{Kind: TriggerInvalidFacts, Reason: "valid timestamp, status, and trigger_kind are required"}
	}

	// Waiting-resume tasks only dispatch once both thread and global pause clear.
	if f.TaskStatus == StatusWaitingResume {
		if !f.EventIsResume {
			return DeferredTriggerDecision{Kind: TriggerNotMatched, Reason: "task is waiting for resume"}
		}
		if f.ThreadPaused || f.GlobalPaused {
			return DeferredTriggerDecision{Kind: TriggerHoldPaused, Reason: "pause is still active; task remains waiting_resume"}
		}
		return DeferredTriggerDecision{Kind: TriggerDispatchNow, Reason: "thread/global pause cleared; dispatching held deferred task"}
	}

	if f.TaskStatus != StatusPending {
		return DeferredTriggerDecision{Kind: TriggerNotMatched, Reason: "task is not pending"}
	}

	switch f.TriggerKind {
	case TriggerAfterBotTurn:
		if !f.EventIsBotTurn || f.EventBotID == "" || f.EventBotID != f.TriggerBotID {
			return DeferredTriggerDecision{Kind: TriggerNotMatched, Reason: "bot turn event does not match trigger_bot_id"}
		}
		if !f.EventBotSuccess {
			return DeferredTriggerDecision{
				Kind:   TriggerCancelOnBotFailure,
				Reason: "trigger bot turn failed; cancelling dependent deferred task",
			}
		}
		if f.ThreadPaused || f.GlobalPaused {
			return DeferredTriggerDecision{
				Kind:   TriggerHoldPaused,
				Reason: "trigger bot completed while thread or daemon is paused; holding until resume",
			}
		}
		return DeferredTriggerDecision{
			Kind:   TriggerDispatchNow,
			Reason: "trigger bot completed cleanly; dispatching deferred task",
		}

	case TriggerAtTime:
		if f.EventIsBotTurn {
			return DeferredTriggerDecision{Kind: TriggerNotMatched, Reason: "at_time task does not fire on bot turn events"}
		}
		if f.RunAt == nil || f.Now.Before(*f.RunAt) {
			return DeferredTriggerDecision{Kind: TriggerNotMatched, Reason: "scheduled run_at has not been reached yet"}
		}
		if f.ThreadPaused || f.GlobalPaused {
			return DeferredTriggerDecision{
				Kind:   TriggerHoldPaused,
				Reason: "scheduled time reached while thread or daemon is paused; holding until resume",
			}
		}
		return DeferredTriggerDecision{
			Kind:   TriggerDispatchNow,
			Reason: "scheduled time reached; dispatching deferred task",
		}
	}

	return DeferredTriggerDecision{Kind: TriggerInvalidFacts, Reason: "unsupported trigger_kind"}
}

// CancelDecisionKind classifies DecideCancelDeferredTask.
type CancelDecisionKind string

const (
	CancelAllowed          CancelDecisionKind = "allowed"
	CancelAlreadyCancelled CancelDecisionKind = "already_cancelled"
	CancelConflict         CancelDecisionKind = "conflict"
	CancelInvalidFacts     CancelDecisionKind = "invalid_facts"
)

// CancelTaskDecision is the typed result of DecideCancelDeferredTask.
type CancelTaskDecision struct {
	Kind   CancelDecisionKind
	Reason string
}

// DecideCancelDeferredTask evaluates whether a deferred task may be cancelled.
func DecideCancelDeferredTask(status TaskStatus) CancelTaskDecision {
	if !ValidTaskStatus(status) {
		return CancelTaskDecision{Kind: CancelInvalidFacts, Reason: "unknown deferred task status"}
	}
	switch status {
	case StatusPending, StatusWaitingResume:
		return CancelTaskDecision{Kind: CancelAllowed, Reason: "deferred task can be cancelled"}
	case StatusCancelled:
		return CancelTaskDecision{Kind: CancelAlreadyCancelled, Reason: "deferred task is already cancelled"}
	default:
		return CancelTaskDecision{Kind: CancelConflict, Reason: "deferred task is already running or finished"}
	}
}

// Package automations owns Conduit's CON-20 event-driven automation domain
// types, storage ports, and pure deterministic loop-guard/trigger rules.
package automations

import (
	"errors"
	"slices"
	"time"
)

var (
	ErrNotFound       = errors.New("automation rule not found")
	ErrInvalidRequest = errors.New("invalid automation rule request")
	ErrUntrustedRule  = errors.New("repository automation rule requires explicit trust before enabling")
)

// TriggerKind enumerates the v1 event triggers defined by spec 021 §2.
type TriggerKind string

const (
	TriggerTaskCompleted      TriggerKind = "on_task_completed"
	TriggerCIFailed           TriggerKind = "on_ci_failed"
	TriggerPRComment          TriggerKind = "on_pr_comment"
	TriggerBoardColumnChanged TriggerKind = "on_board_column_changed"
)

func ValidTriggerKind(k TriggerKind) bool {
	return slices.Contains([]TriggerKind{
		TriggerTaskCompleted,
		TriggerCIFailed,
		TriggerPRComment,
		TriggerBoardColumnChanged,
	}, k)
}

// ActionKind defines what an automation rule does when triggered.
type ActionKind string

const (
	ActionRunBotTurn   ActionKind = "run_bot_turn"
	ActionNotifyThread ActionKind = "notify_thread"
)

func ValidActionKind(k ActionKind) bool {
	return k == ActionRunBotTurn || k == ActionNotifyThread
}

// ExecutionMode controls whether a triggered bot turn is read-only or may create
// an isolated worktree (never touching active user worktrees or merging).
type ExecutionMode string

const (
	ModeReadOnly       ExecutionMode = "read_only"
	ModeActionWorktree ExecutionMode = "action_worktree"
)

func ValidExecutionMode(m ExecutionMode) bool {
	return m == ModeReadOnly || m == ModeActionWorktree
}

// RuleSource tracks whether a rule was authored by the user or discovered from
// a cloned repository's `.conduit/` folder (which requires explicit trust).
type RuleSource string

const (
	SourceUser RuleSource = "user"
	SourceRepo RuleSource = "repo"
)

// ExecutionStatus records the outcome of evaluating or running one rule on one event.
type ExecutionStatus string

const (
	ExecRunning          ExecutionStatus = "running"
	ExecExecuted         ExecutionStatus = "executed"
	ExecSkippedPaused    ExecutionStatus = "skipped_paused"
	ExecSkippedUntrusted ExecutionStatus = "skipped_untrusted"
	ExecSkippedCooldown  ExecutionStatus = "skipped_cooldown"
	ExecSkippedLoopGuard ExecutionStatus = "skipped_loop_guard"
	ExecFailed           ExecutionStatus = "failed"
)

const (
	DefaultCooldownSeconds    = 60
	DefaultMaxTriggersPerHour = 10
	DefaultMaxChainDepth      = 3
	MaxAllowedChainDepth      = 8
	MaxAllowedTriggersPerHour = 120
)

// TriggerFilter narrows which incoming events match a rule.
type TriggerFilter struct {
	SourceBotID   string `json:"source_bot_id,omitempty"`
	TargetColumn  string `json:"target_column,omitempty"`
	BranchPrefix  string `json:"branch_prefix,omitempty"`
	OnlyOnSuccess *bool  `json:"only_on_success,omitempty"`
}

// Rule is a durable event-driven automation rule.
type Rule struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Description        string        `json:"description,omitempty"`
	ProjectID          string        `json:"project_id,omitempty"` // empty = all projects
	TriggerKind        TriggerKind   `json:"trigger_kind"`
	Filter             TriggerFilter `json:"filter"`
	TargetBotID        string        `json:"target_bot_id,omitempty"`
	ActionKind         ActionKind    `json:"action_kind"`
	PromptTemplate     string        `json:"prompt_template,omitempty"`
	ExecutionMode      ExecutionMode `json:"execution_mode"`
	Enabled            bool          `json:"enabled"`
	Trusted            bool          `json:"trusted"`
	Source             RuleSource    `json:"source"`
	CooldownSeconds    int           `json:"cooldown_seconds"`
	MaxTriggersPerHour int           `json:"max_triggers_per_hour"`
	MaxChainDepth      int           `json:"max_chain_depth"`
	LastTriggeredAt    *time.Time    `json:"last_triggered_at,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	UpdatedAt          time.Time     `json:"updated_at"`
}

// Event is one normalized domain event fed into the event-driven automation engine.
type Event struct {
	TriggerKind   TriggerKind `json:"trigger_kind"`
	ProjectID     string      `json:"project_id"`
	ThreadID      string      `json:"thread_id,omitempty"`
	SourceBotID   string      `json:"source_bot_id,omitempty"`
	Branch        string      `json:"branch,omitempty"`
	PRNumber      int         `json:"pr_number,omitempty"`
	CardID        string      `json:"card_id,omitempty"`
	CardTitle     string      `json:"card_title,omitempty"`
	FromColumn    string      `json:"from_column,omitempty"`
	ToColumn      string      `json:"to_column,omitempty"`
	AssignedBotID string      `json:"assigned_bot_id,omitempty"`
	CISummary     string      `json:"ci_summary,omitempty"`
	CommentAuthor string      `json:"comment_author,omitempty"`
	CommentBody   string      `json:"comment_body,omitempty"`
	Success       bool        `json:"success"`
	EntityKey     string      `json:"entity_key,omitempty"`
	ChainDepth    int         `json:"chain_depth,omitempty"`
	OccurredAt    time.Time   `json:"occurred_at,omitempty"`
}

// Execution is the durable audit log row for one rule evaluation/run.
type Execution struct {
	ID          string          `json:"id"`
	RuleID      string          `json:"rule_id"`
	ProjectID   string          `json:"project_id,omitempty"`
	TriggerKind TriggerKind     `json:"trigger_kind"`
	EntityKey   string          `json:"entity_key"`
	ChainDepth  int             `json:"chain_depth"`
	Status      ExecutionStatus `json:"status"`
	Reason      string          `json:"reason,omitempty"`
	Summary     string          `json:"summary,omitempty"`
	WorktreeID  string          `json:"worktree_id,omitempty"`
	ThreadID    string          `json:"thread_id,omitempty"`
	StartedAt   time.Time       `json:"started_at"`
	FinishedAt  *time.Time      `json:"finished_at,omitempty"`
}

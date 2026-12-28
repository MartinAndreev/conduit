// Package schedules defines core domain types, persistence contracts, cron
// parsing, and deterministic scheduling/wake-policy rules for Conduit's local
// global & project scheduled tasks (CON-19 / Spec 021). It performs no I/O and
// acquires no locks.
package schedules

import (
	"errors"
	"time"
)

const (
	MaxNameBytes     = 256
	MaxPromptBytes   = 16 * 1024
	MaxTimezoneBytes = 128
	MaxCronBytes     = 128
	MaxSummaryBytes  = 8 * 1024
	MaxReasonBytes   = 4 * 1024
)

var (
	ErrNotFound        = errors.New("scheduled task not found")
	ErrVersionConflict = errors.New("scheduled task version conflict")
	ErrInvalidRequest  = errors.New("invalid scheduled task request")
)

// Scope distinguishes daemon-wide global schedules from project-scoped schedules.
type Scope string

const (
	ScopeGlobal  Scope = "global"
	ScopeProject Scope = "project"
)

// ScheduleKind identifies how occurrences are computed.
type ScheduleKind string

const (
	KindOnce     ScheduleKind = "once"
	KindInterval ScheduleKind = "interval"
	KindDaily    ScheduleKind = "daily"
	KindWeekly   ScheduleKind = "weekly"
	KindMonthly  ScheduleKind = "monthly"
	KindYearly   ScheduleKind = "yearly"
	KindCron     ScheduleKind = "cron"
)

// ExecutionMode enforces Spec 021's two safe execution modes.
type ExecutionMode string

const (
	// ModeReadOnly runs in an Automation/Digest thread and posts a summary + notification.
	ModeReadOnly ExecutionMode = "read_only"
	// ModeActionWorktree creates a brand-new isolated automation worktree, runs the
	// task, and stops at Draft PR / human review without ever touching active worktrees or merging.
	ModeActionWorktree ExecutionMode = "action_worktree"
)

// WakePolicy governs missed occurrences after machine sleep or daemon downtime.
type WakePolicy string

const (
	// WakePolicySkip skips all missed runs and advances next_run_at to the next future slot.
	WakePolicySkip WakePolicy = "skip"
	// WakePolicyRunOnWake runs at most ONE catch-up execution on wake (within WakeGraceSeconds).
	WakePolicyRunOnWake WakePolicy = "run_on_wake"
)

// RunStatus classifies the outcome of one schedule execution.
type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunCompleted RunStatus = "completed"
	RunFailed    RunStatus = "failed"
	RunSkipped   RunStatus = "skipped"
)

// TriggerKind distinguishes scheduled, wake catch-up, and manual "Run now" invocations.
type TriggerKind string

const (
	TriggerScheduled   TriggerKind = "scheduled"
	TriggerWakeCatchup TriggerKind = "wake_catchup"
	TriggerManual      TriggerKind = "manual"
)

// ScheduleSpec captures the calendar/cron timing specification of a task.
type ScheduleSpec struct {
	Kind            ScheduleKind `json:"kind"`
	Timezone        string       `json:"timezone"`
	CronExpr        string       `json:"cron_expr,omitempty"`
	RunAt           *time.Time   `json:"run_at,omitempty"`
	IntervalMinutes int          `json:"interval_minutes,omitempty"`
	Hour            int          `json:"hour"`
	Minute          int          `json:"minute"`
	Weekdays        []int        `json:"weekdays,omitempty"`     // 0=Sun..6=Sat
	DayOfMonth      int          `json:"day_of_month,omitempty"` // 1..31
	Month           int          `json:"month,omitempty"`        // 1..12
}

// ScheduledTask is a durable global or project-scoped scheduled automation stored in Turso.
type ScheduledTask struct {
	ID               string        `json:"id"`
	Scope            Scope         `json:"scope"`
	ProjectID        string        `json:"project_id,omitempty"`
	Name             string        `json:"name"`
	Prompt           string        `json:"prompt"`
	TargetBotID      string        `json:"target_bot_id"`
	TargetThreadID   string        `json:"target_thread_id,omitempty"`
	HarnessID        string        `json:"harness_id,omitempty"`
	ExecutionMode    ExecutionMode `json:"execution_mode"`
	Spec             ScheduleSpec  `json:"spec"`
	WakePolicy       WakePolicy    `json:"wake_policy"`
	WakeGraceSeconds int64         `json:"wake_grace_seconds"`
	Enabled          bool          `json:"enabled"`
	NextRunAt        *time.Time    `json:"next_run_at,omitempty"`
	LastRunAt        *time.Time    `json:"last_run_at,omitempty"`
	LastRunStatus    RunStatus     `json:"last_run_status,omitempty"`
	Version          int64         `json:"version"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

// ScheduleRun records one durable execution (or skipped missed occurrence) in Turso.
type ScheduleRun struct {
	ID            string        `json:"id"`
	ScheduleID    string        `json:"schedule_id"`
	ScheduleName  string        `json:"schedule_name,omitempty"`
	Scope         Scope         `json:"scope"`
	ProjectID     string        `json:"project_id,omitempty"`
	TargetBotID   string        `json:"target_bot_id"`
	TriggerKind   TriggerKind   `json:"trigger_kind"`
	ExecutionMode ExecutionMode `json:"execution_mode"`
	Status        RunStatus     `json:"status"`
	ThreadID      string        `json:"thread_id,omitempty"`
	WorktreeID    string        `json:"worktree_id,omitempty"`
	DraftPRURL    string        `json:"draft_pr_url,omitempty"`
	Summary       string        `json:"summary,omitempty"`
	ErrorReason   string        `json:"error_reason,omitempty"`
	InputTokens   int64         `json:"input_tokens"`
	OutputTokens  int64         `json:"output_tokens"`
	CostMicroUSD  int64         `json:"cost_micro_usd"`
	ScheduledFor  *time.Time    `json:"scheduled_for,omitempty"`
	StartedAt     time.Time     `json:"started_at"`
	FinishedAt    *time.Time    `json:"finished_at,omitempty"`
}

// ScheduleFilter narrows scheduled task queries.
type ScheduleFilter struct {
	Scope       Scope
	ProjectID   string
	EnabledOnly bool
}

// RunFilter narrows schedule run history queries.
type RunFilter struct {
	ScheduleID string
	ProjectID  string
	Limit      int
}

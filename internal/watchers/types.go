// Package watchers owns Conduit's CON-31 one-shot agent watchers and self-wake
// timers domain types and pure deterministic rules. It performs no I/O.
package watchers

import (
	"errors"
	"time"
)

var (
	ErrInvalidWatcher = errors.New("watchers: invalid watcher request")
	ErrLimitReached   = errors.New("watchers: active watcher limit reached for thread")
	ErrNotFound       = errors.New("watchers: watcher not found")
)

type Kind string

const (
	KindTimer        Kind = "timer"
	KindPRCI         Kind = "pr_ci"
	KindBotTurn      Kind = "bot_turn"
	KindTerminalIdle Kind = "terminal_idle"
)

type CICondition string

const (
	CIFinished CICondition = "finished"
	CIPassed   CICondition = "passed"
	CIFailed   CICondition = "failed"
)

type Status string

const (
	StatusActive        Status = "active"
	StatusWaitingResume Status = "waiting_resume"
	StatusTriggered     Status = "triggered"
	StatusExpired       Status = "expired"
	StatusCancelled     Status = "cancelled"
)

const (
	MaxActivePerThread = 16
	MaxPromptBytes     = 4096
	MinDelay           = 5 * time.Second
	MaxDelay           = 24 * time.Hour
	DefaultTTL         = 2 * time.Hour
	MaxTTL             = 24 * time.Hour
)

// Watcher is a single one-shot wake/event watcher created by a bot or human
// within a thread. Once triggered or expired it never fires again.
type Watcher struct {
	ID               string      `json:"id"`
	ProjectID        string      `json:"project_id"`
	ThreadID         string      `json:"thread_id"`
	ConversationID   string      `json:"conversation_id,omitempty"`
	RequestedByBotID string      `json:"requested_by_bot_id"`
	TargetBotID      string      `json:"target_bot_id"`
	Kind             Kind        `json:"kind"`
	Prompt           string      `json:"prompt"`
	RunAt            *time.Time  `json:"run_at,omitempty"`
	PRNumber         int         `json:"pr_number,omitempty"`
	CICondition      CICondition `json:"ci_condition,omitempty"`
	TriggerBotID     string      `json:"trigger_bot_id,omitempty"`
	TerminalID       string      `json:"terminal_id,omitempty"`
	OutputPattern    string      `json:"output_pattern,omitempty"`
	Status           Status      `json:"status"`
	StatusDetail     string      `json:"status_detail,omitempty"`
	ExpiresAt        time.Time   `json:"expires_at"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
	TriggeredAt      *time.Time  `json:"triggered_at,omitempty"`
}

func (w Watcher) IsOpen() bool {
	return w.Status == StatusActive || w.Status == StatusWaitingResume
}

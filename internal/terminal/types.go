// Package terminal defines domain identities, session snapshots, output frames,
// and typed errors for Conduit's shared multi-tab per-worktree PTY terminal.
// It performs no I/O and depends strictly inward on internal/terminal/rules.
package terminal

import (
	"errors"
	"time"
)

// ID uniquely identifies one live or exited PTY terminal tab.
type ID string

// Status describes the lifecycle state of a terminal tab.
type Status string

const (
	StatusRunning Status = "running"
	StatusExited  Status = "exited"
	StatusClosing Status = "closing"
	StatusClosed  Status = "closed"
)

// ActorKind distinguishes human interactive input from MCP bot commands.
type ActorKind string

const (
	ActorHuman ActorKind = "human"
	ActorBot   ActorKind = "bot"
)

var (
	ErrNotFound            = errors.New("terminal tab not found")
	ErrClosed              = errors.New("terminal tab is closed")
	ErrLimitReached        = errors.New("terminal tab limit reached")
	ErrInvalidWorkingDir   = errors.New("terminal working directory is outside allowed worktree root")
	ErrInvalidDimensions   = errors.New("invalid terminal dimensions")
	ErrBotAccessDenied     = errors.New("bot access to terminal tab is disabled or out of scope")
	ErrCrossProjectAccess  = errors.New("cross-project terminal access denied")
	ErrInputTooLarge       = errors.New("terminal input exceeds maximum allowed size")
	ErrPlatformUnsupported = errors.New("pty terminals are not supported on this platform")
)

// Session is the immutable metadata snapshot for one per-worktree terminal tab.
type Session struct {
	ID             ID         `json:"id"`
	ProjectID      string     `json:"project_id"`
	ThreadID       string     `json:"thread_id,omitempty"`
	WorktreeID     string     `json:"worktree_id,omitempty"`
	Name           string     `json:"name"`
	Cwd            string     `json:"cwd"`
	Shell          string     `json:"shell"`
	Cols           int        `json:"cols"`
	Rows           int        `json:"rows"`
	Status         Status     `json:"status"`
	ExitCode       *int       `json:"exit_code,omitempty"`
	OwnerActor     ActorKind  `json:"owner_actor,omitempty"`
	SharedWithBots bool       `json:"shared_with_bots"`
	LastActor      ActorKind  `json:"last_actor,omitempty"`
	LastBotID      string     `json:"last_bot_id,omitempty"`
	PID            int        `json:"pid,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	ExitedAt       *time.Time `json:"exited_at,omitempty"`
}

// OutputChunk is one sequence-ordered slice of raw PTY output bytes.
type OutputChunk struct {
	TerminalID ID        `json:"terminal_id"`
	Seq        uint64    `json:"seq"`
	Data       []byte    `json:"-"`
	Text       string    `json:"data,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

// ReadSnapshot captures a bounded tail of terminal output for initial replay or MCP reads.
type ReadSnapshot struct {
	TerminalID ID     `json:"terminal_id"`
	Status     Status `json:"status"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	LastSeq    uint64 `json:"last_seq"`
	Content    string `json:"content"`
	Truncated  bool   `json:"truncated"`
}

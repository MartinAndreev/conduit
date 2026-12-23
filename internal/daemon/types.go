// Package daemon defines core domain identities, lifecycle states, event
// envelopes, and typed errors for the local Conduit headless daemon.
package daemon

import (
	"encoding/json"
	"errors"
	"time"
)

// InstanceID uniquely identifies one running daemon process incarnation.
type InstanceID string

// State describes the lifecycle phase of one daemon instance.
type State string

const (
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateDraining State = "draining"
	StateStopped  State = "stopped"
)

const (
	KindStreamHello          = "stream.hello"
	KindStreamReplayEnd      = "stream.replay_end"
	KindStreamResyncRequired = "stream.resync_required"
	KindDaemonShuttingDown   = "daemon.shutting_down"
	KindStartupUpdated       = "startup.updated"
	KindProjectsUpdated      = "projects.updated"
	KindBotsUpdated          = "bots.updated"
	KindBotMemoryUpdated     = "bot_memory.updated"
	KindRepoTrustUpdated     = "repo_trust.updated"
	KindChatMessageCreated   = "chat.message_created"
	KindChatBotTurnStarted   = "chat.bot_turn_started"
	KindChatBotTurnComplete  = "chat.bot_turn_completed"
	KindChatThreadPaused     = "chat.thread_paused"
	KindChatThreadResumed    = "chat.thread_resumed"
	KindChatGlobalPaused     = "chat.global_paused"
	KindChatGlobalResumed    = "chat.global_resumed"
	KindChatCompacted        = "chat.compacted"
	KindChatSettingsUpdated  = "chat.settings_updated"
	KindApprovalCreated      = "approval.created"
	KindApprovalUpdated      = "approval.updated"
	KindNotificationCreated  = "notification.created"
	KindNotificationUpdated  = "notification.updated"
	KindDeferredTaskCreated  = "assistant.deferred_task_created"
	KindDeferredTaskUpdated  = "assistant.deferred_task_updated"
	KindThreadCreated        = "thread.created"
	KindThreadUpdated        = "thread.updated"
	KindThreadPromoted       = "thread.promoted"
	KindThreadArchived       = "thread.archived"
	KindWorktreeCreated      = "worktree.created"
	KindWorktreeUpdated      = "worktree.updated"
	KindWorktreeMerged       = "worktree.merged"
	KindWorktreeConflict     = "worktree.conflict"
	KindWorktreeDeleted      = "worktree.deleted"
	KindWorktreeReconciled   = "worktree.reconciled"
	KindWorkbenchTodoUpdated = "workbench.todo_updated"
	KindWorkbenchNoteUpdated = "workbench.note_updated"
	KindTerminalCreated      = "terminal.created"
	KindTerminalUpdated      = "terminal.updated"
	KindTerminalExited       = "terminal.exited"
	KindTerminalClosed       = "terminal.closed"
)

// EnvelopePayloadVersion is the current wire schema version for daemon envelopes.
const EnvelopePayloadVersion uint32 = 1

var (
	ErrAlreadyRunning     = errors.New("conduit daemon is already running for this data directory")
	ErrUnauthorized       = errors.New("daemon request is unauthorized")
	ErrDraining           = errors.New("conduit daemon is draining")
	ErrSlowConsumer       = errors.New("event subscriber fell behind the bounded buffer")
	ErrInvalidTransition  = errors.New("invalid daemon lifecycle transition")
	ErrNotSocket          = errors.New("existing path at daemon socket location is not a socket")
	ErrDescriptorNotFound = errors.New("daemon runtime descriptor not found")
	ErrShutdownIncomplete = errors.New("daemon shutdown did not complete cleanly within budget")
)

// RuntimeInfo is the local discovery descriptor published atomically to
// ~/.conduit/daemon.json with 0600 permissions while the single-writer lock is held.
type RuntimeInfo struct {
	InstanceID InstanceID `json:"instance_id"`
	PID        int        `json:"pid"`
	StartedAt  time.Time  `json:"started_at"`
	UnixSocket string     `json:"unix_socket,omitempty"`
	HTTPURL    string     `json:"http_url"`
	AuthToken  string     `json:"auth_token"`
}

// Envelope is a versioned, cursor-ordered daemon event delivered over WebSocket.
// Control messages (stream.hello, stream.replay_end, stream.resync_required)
// carry Cursor == 0; domain and lifecycle events carry strictly monotonic cursors >= 1.
type Envelope struct {
	Cursor         uint64          `json:"cursor"`
	InstanceID     InstanceID      `json:"instance_id"`
	EventID        string          `json:"event_id"`
	Kind           string          `json:"kind"`
	OccurredAt     time.Time       `json:"occurred_at"`
	PayloadVersion uint32          `json:"payload_version"`
	Payload        json.RawMessage `json:"payload"`
}

// HelloPayload is sent immediately when a WebSocket event subscription opens.
type HelloPayload struct {
	InstanceID   InstanceID `json:"instance_id"`
	HeadCursor   uint64     `json:"head_cursor"`
	OldestCursor uint64     `json:"oldest_cursor"`
}

// ReplayEndPayload marks the exact boundary between replayed events and live delivery.
type ReplayEndPayload struct {
	InstanceID InstanceID `json:"instance_id"`
	HeadCursor uint64     `json:"head_cursor"`
}

// ResyncRequiredPayload instructs a reconnecting client to refresh HTTP state
// snapshots before continuing live streaming from HeadCursor.
type ResyncRequiredPayload struct {
	InstanceID   InstanceID `json:"instance_id"`
	HeadCursor   uint64     `json:"head_cursor"`
	OldestCursor uint64     `json:"oldest_cursor"`
	Reason       string     `json:"reason"`
}

// CleanupObserver exposes the completion state of an owned process cleanup
// whose lifetime may outlive a bounded shutdown wait.
type CleanupObserver interface {
	Done() <-chan struct{}
	Complete() bool
}

// PendingCleanup identifies one owned cleanup that did not complete before the
// shutdown timeout expired.
type PendingCleanup struct {
	ID       string
	Observer CleanupObserver
}

// ShutdownReport summarizes the observable result of a bounded daemon shutdown.
type ShutdownReport struct {
	Complete       bool
	Pending        []PendingCleanup
	HTTPDrainErr   error
	CleanupErr     error
	ArtifactErr    error
	LockReleaseErr error
	Err            error
}

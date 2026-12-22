package assistant

import (
	"context"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
)

// TaskTransitionRequest describes a CAS status transition on a DeferredTask.
type TaskTransitionRequest struct {
	ID              string
	ExpectedVersion int64
	NewStatus       TaskStatus
	StatusReason    string
	TriggeredAt     *time.Time
	CompletedAt     *time.Time
	ResultMessageID string
	UpdatedAt       time.Time
}

// Store is the consumer-side durable persistence port for deferred chat tasks.
// Implemented by internal/storage/turso.
type Store interface {
	CreateDeferredTask(ctx context.Context, task DeferredTask) (DeferredTask, error)
	GetDeferredTask(ctx context.Context, id string) (DeferredTask, bool, error)
	ListDeferredTasks(ctx context.Context, filter DeferredTaskFilter) ([]DeferredTask, error)
	CountPendingDeferredTasks(ctx context.Context, projectID, threadID string) (int, error)
	TransitionDeferredTask(ctx context.Context, req TaskTransitionRequest) (DeferredTask, bool, error)
}

// DispatchTargetBotRequest sends a prompt targeted at TargetBotID in a thread's
// group chat (used for @assistant bot pings and firing deferred chat tasks).
type DispatchTargetBotRequest struct {
	ProjectID   string
	ThreadID    string
	TargetBotID bots.BotID
	AuthorID    string
	Prompt      string
}

// ChatOrchestratorPort is the consumer-side port over internal/app/chat.Service.
type ChatOrchestratorPort interface {
	OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error)
	GetThreadSnapshot(ctx context.Context, projectID, threadID string, messageLimit int) (ThreadChatView, error)
	GetThreadSettings(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domainchat.ThreadSettings, int, error)
	ResumeThread(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	IsGlobalPaused() bool
	DispatchTargetBot(ctx context.Context, req DispatchTargetBotRequest) (domainchat.Message, error)
}

// ThreadChatView is the bounded read-only group-chat view used by
// @assistant's immediate SummarizeThread action (never includes Private DMs).
type ThreadChatView struct {
	Conversation     domainchat.Conversation
	Settings         domainchat.ThreadSettings
	LatestCompaction *domainchat.CompactionCheckpoint
	Messages         []domainchat.Message
	ActiveThreadBots int
}

// NotificationPublisher records durable notifications for deferred task
// lifecycle events and orchestrator actions.
type NotificationPublisher interface {
	CreateNotification(ctx context.Context, notif domainapprovals.Notification) (domainapprovals.Notification, error)
}

package approvals

import (
	"context"
	"time"
)

// TransitionRequest describes an optimistic-concurrency state transition on
// one durable approval card (`WHERE id = ? AND version = ExpectedVersion`).
type TransitionRequest struct {
	ID                  string
	ExpectedVersion     int64
	NewStatus           Status
	DecidedBy           string
	DecidedAt           *time.Time
	DismissReason       string
	ExecutionResultJSON string
	ErrorCode           string
	ErrorMessage        string
	IdempotencyKey      string
	ExecutedAt          *time.Time
	UpdatedAt           time.Time
}

// Store is the consumer-side durable persistence port for approval cards and
// notifications. Implemented by internal/storage/turso.
type Store interface {
	CreateApproval(ctx context.Context, card ApprovalCard, notif *Notification) (ApprovalCard, *Notification, error)
	GetApproval(ctx context.Context, id string) (ApprovalCard, bool, error)
	ListApprovals(ctx context.Context, filter ApprovalFilter) ([]ApprovalCard, error)
	AttachChatMessage(ctx context.Context, approvalID, conversationID, messageID string) error
	// TransitionApproval atomically applies a compare-and-swap status update.
	// Returns (updated, true, nil) on success or (zero, false, nil) when
	// ExpectedVersion did not match (concurrent resolution race).
	TransitionApproval(ctx context.Context, req TransitionRequest) (ApprovalCard, bool, error)

	CreateNotification(ctx context.Context, notif Notification) (Notification, error)
	GetNotification(ctx context.Context, id string) (Notification, bool, error)
	ListNotifications(ctx context.Context, filter NotificationFilter) ([]Notification, error)
	MarkNotificationRead(ctx context.Context, id string, readAt time.Time) (Notification, error)
	DismissNotification(ctx context.Context, id string, dismissedAt time.Time) (Notification, error)
	MarkApprovalNotificationsRead(ctx context.Context, approvalID string, readAt time.Time) error
}

// ActionExecutor performs one approved external side effect. It is ONLY called
// after a human 1-click Approve transitions the durable card to StatusExecuting.
type ActionExecutor interface {
	ExecuteApprovedAction(ctx context.Context, card ApprovalCard) (ActionExecutionResult, error)
}

// ChatCardPublisher posts a durable card notice when an approval card is created
// or resolved. An empty conversationID means the thread's group chat; a card from
// a private chat names that chat, so its content does not reach the group.
type ChatCardPublisher interface {
	PublishApprovalCard(ctx context.Context, projectID, threadID, conversationID, content string) (postedTo, messageID string, err error)
}

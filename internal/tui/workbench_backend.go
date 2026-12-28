package tui

import (
	"context"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainbots "github.com/MartinAndreev/conduit/internal/bots"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	domaindaemon "github.com/MartinAndreev/conduit/internal/daemon"
	daemonclient "github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

// EventStreamPort abstracts the daemon's monotonic WebSocket event stream so
// the TUI remains a thin transport client testable without real sockets.
type EventStreamPort interface {
	Next(ctx context.Context) (domaindaemon.Envelope, error)
	LastCursor() uint64
	InstanceID() domaindaemon.InstanceID
	Close() error
}

// WorkbenchBackend is the narrow consumer-side port between the lightweight
// TUI and the local Go headless daemon HTTP+WS API. The TUI executes zero
// business logic locally; every read and mutation delegates to the daemon.
type WorkbenchBackend interface {
	Health(ctx context.Context) (domaindaemon.HealthStatus, error)
	ReadCatalog(ctx context.Context) (domaindaemon.CatalogResponse, error)
	ListBots(ctx context.Context, projectID, repoRoot string) ([]domainbots.EffectiveBotProfile, error)
	ListThreads(ctx context.Context, filter domainthreads.ThreadFilter) ([]domainthreads.Thread, error)
	CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error)
	ListWorktrees(ctx context.Context, projectID, threadID string) ([]domainthreads.WorktreeView, error)

	OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error)
	OpenThreadDM(ctx context.Context, projectID, threadID, botID string) (domainchat.Conversation, error)
	OpenGlobalHomeChat(ctx context.Context, botID string) (domainchat.Conversation, error)
	ListChatMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]domainchat.Message, error)
	GetThreadChatSettings(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	SendChatMessage(ctx context.Context, conversationID string, req appchat.SendMessageRequest) (appchat.SendMessageResult, error)
	PauseThreadChat(ctx context.Context, projectID, threadID, reason string, stop bool) error
	ResumeThreadChat(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error)
	PauseGlobalChat(ctx context.Context, reason string, stop bool) (appchat.GlobalPauseState, error)
	ResumeGlobalChat(ctx context.Context) (appchat.GlobalPauseState, error)

	ListApprovals(ctx context.Context, filter domainapprovals.ApprovalFilter) ([]domainapprovals.ApprovalCard, error)
	ApproveCard(ctx context.Context, req appapprovals.ApproveRequest) (appapprovals.ResolveResult, error)
	DismissCard(ctx context.Context, req appapprovals.DismissRequest) (appapprovals.ResolveResult, error)
	ListNotifications(ctx context.Context, filter domainapprovals.NotificationFilter) ([]domainapprovals.Notification, error)

	ListTodos(ctx context.Context, projectID, threadID string) ([]projectstate.Todo, error)
	ListHandovers(ctx context.Context, projectID, threadID string, limit int) ([]projectstate.Handover, error)
	ListCachedPullRequests(ctx context.Context, projectID, threadID string) ([]projectstate.PullRequestCache, error)
	ListVerifications(ctx context.Context, projectID, threadID string) ([]projectstate.VerificationRun, error)

	SubscribeEvents(ctx context.Context, opts daemonclient.SubscribeOptions) (EventStreamPort, error)
	Close()
}

// DaemonBackend adapts *daemonclient.Client to WorkbenchBackend.
type DaemonBackend struct {
	Client *daemonclient.Client
}

var _ WorkbenchBackend = (*DaemonBackend)(nil)

func NewDaemonBackend(c *daemonclient.Client) *DaemonBackend {
	return &DaemonBackend{Client: c}
}

func (b *DaemonBackend) Health(ctx context.Context) (domaindaemon.HealthStatus, error) {
	return b.Client.Health(ctx)
}

func (b *DaemonBackend) ReadCatalog(ctx context.Context) (domaindaemon.CatalogResponse, error) {
	return b.Client.ReadCatalog(ctx)
}

func (b *DaemonBackend) ListBots(ctx context.Context, projectID, repoRoot string) ([]domainbots.EffectiveBotProfile, error) {
	return b.Client.ListBots(ctx, projectID, repoRoot)
}

func (b *DaemonBackend) ListThreads(ctx context.Context, filter domainthreads.ThreadFilter) ([]domainthreads.Thread, error) {
	return b.Client.ListThreads(ctx, filter)
}

func (b *DaemonBackend) CreateThread(ctx context.Context, req appthreads.CreateThreadRequest) (appthreads.ThreadDetail, error) {
	return b.Client.CreateThread(ctx, req)
}

func (b *DaemonBackend) ListWorktrees(ctx context.Context, projectID, threadID string) ([]domainthreads.WorktreeView, error) {
	return b.Client.ListWorktrees(ctx, projectID, threadID)
}

func (b *DaemonBackend) OpenGroupChat(ctx context.Context, projectID, threadID string) (domainchat.Conversation, error) {
	return b.Client.OpenGroupChat(ctx, projectID, threadID)
}

func (b *DaemonBackend) OpenThreadDM(ctx context.Context, projectID, threadID, botID string) (domainchat.Conversation, error) {
	return b.Client.OpenThreadDM(ctx, projectID, threadID, botID)
}

func (b *DaemonBackend) OpenGlobalHomeChat(ctx context.Context, botID string) (domainchat.Conversation, error) {
	return b.Client.OpenGlobalHomeChat(ctx, botID)
}

func (b *DaemonBackend) ListChatMessages(ctx context.Context, conversationID string, afterSeq int64, limit int) ([]domainchat.Message, error) {
	return b.Client.ListChatMessages(ctx, conversationID, afterSeq, limit)
}

func (b *DaemonBackend) GetThreadChatSettings(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error) {
	return b.Client.GetThreadChatSettings(ctx, projectID, threadID)
}

func (b *DaemonBackend) SendChatMessage(ctx context.Context, conversationID string, req appchat.SendMessageRequest) (appchat.SendMessageResult, error) {
	return b.Client.SendChatMessage(ctx, conversationID, req)
}

func (b *DaemonBackend) PauseThreadChat(ctx context.Context, projectID, threadID, reason string, stop bool) error {
	return b.Client.PauseThreadChat(ctx, projectID, threadID, reason, stop)
}

func (b *DaemonBackend) ResumeThreadChat(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error) {
	return b.Client.ResumeThreadChat(ctx, projectID, threadID)
}

func (b *DaemonBackend) PauseGlobalChat(ctx context.Context, reason string, stop bool) (appchat.GlobalPauseState, error) {
	return b.Client.PauseGlobalChat(ctx, reason, stop)
}

func (b *DaemonBackend) ResumeGlobalChat(ctx context.Context) (appchat.GlobalPauseState, error) {
	return b.Client.ResumeGlobalChat(ctx)
}

func (b *DaemonBackend) ListApprovals(ctx context.Context, filter domainapprovals.ApprovalFilter) ([]domainapprovals.ApprovalCard, error) {
	return b.Client.ListApprovals(ctx, filter)
}

func (b *DaemonBackend) ApproveCard(ctx context.Context, req appapprovals.ApproveRequest) (appapprovals.ResolveResult, error) {
	return b.Client.ApproveCard(ctx, req)
}

func (b *DaemonBackend) DismissCard(ctx context.Context, req appapprovals.DismissRequest) (appapprovals.ResolveResult, error) {
	return b.Client.DismissCard(ctx, req)
}

func (b *DaemonBackend) ListNotifications(ctx context.Context, filter domainapprovals.NotificationFilter) ([]domainapprovals.Notification, error) {
	return b.Client.ListNotifications(ctx, filter)
}

func (b *DaemonBackend) ListTodos(ctx context.Context, projectID, threadID string) ([]projectstate.Todo, error) {
	return b.Client.ListTodos(ctx, projectID, threadID)
}

func (b *DaemonBackend) ListHandovers(ctx context.Context, projectID, threadID string, limit int) ([]projectstate.Handover, error) {
	return b.Client.ListHandovers(ctx, projectID, threadID, limit)
}

func (b *DaemonBackend) ListCachedPullRequests(ctx context.Context, projectID, threadID string) ([]projectstate.PullRequestCache, error) {
	return b.Client.ListCachedPullRequests(ctx, projectID, threadID)
}

func (b *DaemonBackend) ListVerifications(ctx context.Context, projectID, threadID string) ([]projectstate.VerificationRun, error) {
	return b.Client.ListVerifications(ctx, projectID, threadID)
}

func (b *DaemonBackend) SubscribeEvents(ctx context.Context, opts daemonclient.SubscribeOptions) (EventStreamPort, error) {
	return b.Client.SubscribeEvents(ctx, opts)
}

func (b *DaemonBackend) Close() {
	if b.Client != nil {
		b.Client.Close()
	}
}

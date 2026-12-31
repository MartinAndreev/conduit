package httpapi_test

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	appassistant "github.com/MartinAndreev/conduit/internal/app/assistant"
	appchat "github.com/MartinAndreev/conduit/internal/app/chat"
	appdaemon "github.com/MartinAndreev/conduit/internal/app/daemon"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/approvals/rules"
	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
	"github.com/MartinAndreev/conduit/internal/daemon/client"
	"github.com/MartinAndreev/conduit/internal/daemon/httpapi"
	"github.com/MartinAndreev/conduit/internal/daemoninfra/lock"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
	"github.com/MartinAndreev/conduit/internal/testtemp"
)

func TestApprovalsNotificationsAndDeferredTasksHTTPAPI(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp(testtemp.Root(), "cnd-asst-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	paths, err := lock.ResolvePaths(ctx, func() (string, error) { return home, nil })
	if err != nil {
		t.Fatalf("ResolvePaths: %v", err)
	}
	store, err := turso.Open(ctx, filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	defer store.Close()

	var execCount atomic.Int32
	execReg := domainapprovals.NewExecutorRegistry()
	execReg.Register(domainmcp.ToolPRComment, domainapprovals.ExecutorFunc(func(_ context.Context, _ domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
		execCount.Add(1)
		return domainapprovals.ActionExecutionResult{OutputJSON: `{"ok":true}`}, nil
	}))

	now := time.Date(2026, 12, 22, 22, 30, 0, 0, time.UTC)
	svc, err := appdaemon.New(appdaemon.Config{
		Locker:     testDataDirLocker{paths: paths},
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatalf("appdaemon.New: %v", err)
	}
	publishLive := func(kind string, payload any) { _, _ = svc.Bus().Publish(kind, payload) }
	chatSvc := appchat.NewService(appchat.Service{
		Store:          store.Chat(),
		ApprovalsStore: store.Approvals(),
		DeferredStore:  store.Assistant(),
		Now:            func() time.Time { return now },
		PublishLive:    publishLive,
	})
	approvalsSvc := &appapprovals.Service{
		Store:       store.Approvals(),
		Executor:    execReg,
		ChatCards:   chatSvc,
		Now:         func() time.Time { return now },
		PublishLive: publishLive,
	}
	assistantSvc := appassistant.NewService(appassistant.Config{
		Store:         store.Assistant(),
		Chat:          chatSvc.AssistantOrchestrator(),
		Notifications: approvalsSvc,
		Now:           func() time.Time { return now },
		PublishLive:   publishLive,
	})
	svc.SetChat(chatSvc)
	svc.SetApprovals(approvalsSvc)
	svc.SetAssistant(assistantSvc)

	srv := httpapi.NewServer(svc, httpapi.Options{})
	info, err := svc.Start(ctx, srv)
	if err != nil {
		t.Fatalf("daemon Start: %v", err)
	}
	defer svc.Shutdown(context.Background())

	cli, err := client.New(info, client.Options{})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}

	// Create a pending approval card via ApprovalGate (as MCP would).
	argsJSON := `{"body":"Ready to merge","pr_id":"55"}`
	hash := rules.ComputeBindingHash(domainmcp.ToolPRComment, argsJSON, "proj-1", "thread-1", "assistant")
	pending, err := approvalsSvc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          domainmcp.ToolPRComment,
		CanonicalArgsJSON: argsJSON,
		BindingHash:       hash,
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("RequestApproval: %v", err)
	}

	// Create a deferred chat task over HTTP API.
	task, err := cli.DeferTask(ctx, appassistant.DeferTaskRequest{
		ProjectID:    "proj-1",
		ThreadID:     "thread-1",
		TriggerKind:  domainassistant.TriggerAfterBotTurn,
		TriggerBotID: "coder",
		TargetBotID:  "reviewer",
		Prompt:       "Review PR #55 after @coder finishes",
	})
	if err != nil {
		t.Fatalf("cli.DeferTask: %v", err)
	}

	// Verify HTTP snapshot recovery endpoints (spec 014 D4).
	snap, err := cli.GetThreadChatSnapshot(ctx, "proj-1", "thread-1", 50)
	if err != nil {
		t.Fatalf("GetThreadChatSnapshot: %v", err)
	}
	if len(snap.PendingApprovals) != 1 || snap.PendingApprovals[0].ID != pending.ApprovalID {
		t.Fatalf("expected pending approval in ThreadSnapshot, got %+v", snap.PendingApprovals)
	}
	if len(snap.DeferredTasks) != 1 || snap.DeferredTasks[0].ID != task.ID {
		t.Fatalf("expected deferred task in ThreadSnapshot, got %+v", snap.DeferredTasks)
	}

	cards, err := cli.ListApprovals(ctx, domainapprovals.ApprovalFilter{ProjectID: "proj-1", Statuses: []domainapprovals.Status{domainapprovals.StatusPending}})
	if err != nil || len(cards) != 1 {
		t.Fatalf("ListApprovals: (%+v, %v)", cards, err)
	}
	notifs, err := cli.ListNotifications(ctx, domainapprovals.NotificationFilter{UnreadOnly: true})
	if err != nil || len(notifs) != 1 {
		t.Fatalf("ListNotifications: (%+v, %v)", notifs, err)
	}

	// 1-click Approve over HTTP twice -> idempotent!
	r1, err := cli.ApproveCard(ctx, appapprovals.ApproveRequest{ApprovalID: pending.ApprovalID, ExpectedBindingHash: hash})
	if err != nil || !r1.Executed || r1.Idempotent || r1.Card.Status != domainapprovals.StatusExecuted {
		t.Fatalf("first ApproveCard: (%+v, %v)", r1, err)
	}
	r2, err := cli.ApproveCard(ctx, appapprovals.ApproveRequest{ApprovalID: pending.ApprovalID, ExpectedBindingHash: hash})
	if err != nil || r2.Executed || !r2.Idempotent || r2.Card.Status != domainapprovals.StatusExecuted {
		t.Fatalf("second ApproveCard must be idempotent: (%+v, %v)", r2, err)
	}
	if execCount.Load() != 1 {
		t.Fatalf("expected exactly 1 execution across HTTP reconnect retry, got %d", execCount.Load())
	}

	// Summary & cancel deferred task over HTTP.
	summary, err := cli.GetAssistantSummary(ctx, "proj-1", "thread-1", 20)
	if err != nil || summary.ThreadID != "thread-1" {
		t.Fatalf("GetAssistantSummary: (%+v, %v)", summary, err)
	}
	cancelled, err := cli.CancelDeferredTask(ctx, task.ID, "no longer needed")
	if err != nil || cancelled.Status != domainassistant.StatusCancelled {
		t.Fatalf("CancelDeferredTask: (%+v, %v)", cancelled, err)
	}
}

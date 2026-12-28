package approvals_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appapprovals "github.com/MartinAndreev/conduit/internal/app/approvals"
	domain "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/approvals/rules"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

type stubChatCards struct {
	mu       sync.Mutex
	messages []string
}

func (c *stubChatCards) PublishApprovalCard(_ context.Context, projectID, threadID, _, content string) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.messages = append(c.messages, content)
	return "chat_" + projectID + "_" + threadID, "msg_card", nil
}

func openTestStore(t *testing.T) *turso.Store {
	t.Helper()
	store, err := turso.Open(context.Background(), filepath.Join(t.TempDir(), "conduit.db"))
	if err != nil {
		t.Fatalf("turso.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestApprovalFlowIdempotentAcrossReconnectAndConcurrentClicks(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

	var execCalls atomic.Int32
	execReg := domain.NewExecutorRegistry()
	execReg.Register(domainmcp.ToolPRComment, domain.ExecutorFunc(func(_ context.Context, card domain.ApprovalCard) (domain.ActionExecutionResult, error) {
		execCalls.Add(1)
		time.Sleep(15 * time.Millisecond)
		return domain.ActionExecutionResult{
			OutputJSON: `{"comment_id":"gh_999"}`,
			Summary:    "Posted comment to PR",
		}, nil
	}))

	chatCards := &stubChatCards{}
	var liveEvents []string
	var evMu sync.Mutex
	svc := &appapprovals.Service{
		Store:     store.Approvals(),
		Executor:  execReg,
		ChatCards: chatCards,
		Now:       func() time.Time { return now },
		PublishLive: func(kind string, _ any) {
			evMu.Lock()
			liveEvents = append(liveEvents, kind)
			evMu.Unlock()
		},
	}

	argsJSON := `{"body":"Looks good","pr_id":"42","provider":"github"}`
	hash := rules.ComputeBindingHash(domainmcp.ToolPRComment, argsJSON, "proj-1", "thread-1", "assistant")

	pending, err := svc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		LeaseID:           "mcplease_1",
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          domainmcp.ToolPRComment,
		CanonicalArgsJSON: argsJSON,
		BindingHash:       hash,
		AgentRationale:    "Reviewer approved changes",
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("RequestApproval: %v", err)
	}
	if pending.Status != "pending_approval" {
		t.Fatalf("unexpected pending status: %+v", pending)
	}
	if execCalls.Load() != 0 {
		t.Fatalf("external action executed before approval! calls=%d", execCalls.Load())
	}

	// Verify durable pending notification exists.
	notifs, err := svc.ListNotifications(ctx, domain.NotificationFilter{ProjectID: "proj-1", UnreadOnly: true})
	if err != nil || len(notifs) != 1 || notifs[0].ApprovalID != pending.ApprovalID {
		t.Fatalf("expected 1 unread approval notification, got (%+v, %v)", notifs, err)
	}

	// Hammer Approve concurrently from 8 goroutines (simulating duplicate clicks).
	const workers = 8
	var wg sync.WaitGroup
	results := make([]appapprovals.ResolveResult, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = svc.Approve(ctx, appapprovals.ApproveRequest{
				ApprovalID:          pending.ApprovalID,
				ActorID:             "martin",
				ExpectedBindingHash: hash,
				ExpectedVersion:     1,
				IdempotencyKey:      "click-1",
			})
		}(i)
	}
	wg.Wait()

	if got := execCalls.Load(); got != 1 {
		t.Fatalf("external connector must execute EXACTLY ONCE across concurrent approvals, got %d", got)
	}
	executedCount := 0
	idempotentCount := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d returned unexpected error: %v", i, errs[i])
		}
		if results[i].Executed {
			executedCount++
		}
		if results[i].Idempotent {
			idempotentCount++
		}
	}
	if executedCount != 1 || idempotentCount != workers-1 {
		t.Fatalf("expected 1 executed + %d idempotent, got %d executed + %d idempotent", workers-1, executedCount, idempotentCount)
	}

	// Simulate reconnect with a fresh Service instance over the same Turso DB and
	// replay Approve with the original stale ExpectedVersion=1 -> MUST be idempotent!
	reconnectedSvc := &appapprovals.Service{
		Store:    store.Approvals(),
		Executor: execReg,
		Now:      func() time.Time { return now.Add(time.Hour) }, // even after original TTL!
	}
	replay, err := reconnectedSvc.Approve(ctx, appapprovals.ApproveRequest{
		ApprovalID:      pending.ApprovalID,
		ExpectedVersion: 1,
	})
	if err != nil {
		t.Fatalf("reconnect Approve replay failed: %v", err)
	}
	if !replay.Idempotent || replay.Executed || replay.Card.Status != domain.StatusExecuted {
		t.Fatalf("expected idempotent replay of executed card, got %+v", replay)
	}
	if execCalls.Load() != 1 {
		t.Fatalf("reconnect replay re-executed external connector! calls=%d", execCalls.Load())
	}

	// Dismissing an already-executed card must conflict.
	if _, err := reconnectedSvc.Dismiss(ctx, appapprovals.DismissRequest{ApprovalID: pending.ApprovalID}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict dismissing executed card, got %v", err)
	}
}

func TestApprovalConnectorUnavailableDismissAndExpiry(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

	svc := &appapprovals.Service{
		Store:    store.Approvals(),
		Executor: domain.NewExecutorRegistry(), // no connectors registered
		Now:      func() time.Time { return now },
	}

	// 1) Approve without connector records connector_unavailable cleanly (no fake success).
	argsPM := `{"action":"comment","comment":"Done","issue_id":"CON-7","provider":"linear"}`
	hashPM := rules.ComputeBindingHash(domainmcp.ToolPMUpdate, argsPM, "proj-1", "thread-1", "assistant")
	p1, err := svc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          domainmcp.ToolPMUpdate,
		CanonicalArgsJSON: argsPM,
		BindingHash:       hashPM,
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("RequestApproval PM: %v", err)
	}
	res1, err := svc.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: p1.ApprovalID})
	if err != nil {
		t.Fatalf("Approve PM: %v", err)
	}
	if res1.Card.Status != domain.StatusConnectorUnavailable || res1.Card.ErrorCode != "connector_unavailable" {
		t.Fatalf("expected connector_unavailable, got %+v", res1.Card)
	}
	// Replaying Approve stays idempotent.
	res1Again, err := svc.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: p1.ApprovalID})
	if err != nil || !res1Again.Idempotent || res1Again.Card.Status != domain.StatusConnectorUnavailable {
		t.Fatalf("expected idempotent replay on connector_unavailable, got (%+v, %v)", res1Again, err)
	}

	// 2) Dismiss flow + idempotent replay + approve conflict.
	argsWT := `{"force":false,"worktree_id":"wt-9"}`
	hashWT := rules.ComputeBindingHash(domainmcp.ToolWorktreeDelete, argsWT, "proj-1", "thread-1", "assistant")
	p2, err := svc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          domainmcp.ToolWorktreeDelete,
		CanonicalArgsJSON: argsWT,
		BindingHash:       hashWT,
		CreatedAt:         now,
		ExpiresAt:         now.Add(15 * time.Minute),
	})
	if err != nil {
		t.Fatalf("RequestApproval WT: %v", err)
	}
	d1, err := svc.Dismiss(ctx, appapprovals.DismissRequest{ApprovalID: p2.ApprovalID, Reason: "still needed"})
	if err != nil || d1.Card.Status != domain.StatusDismissed {
		t.Fatalf("Dismiss failed: (%+v, %v)", d1, err)
	}
	d2, err := svc.Dismiss(ctx, appapprovals.DismissRequest{ApprovalID: p2.ApprovalID})
	if err != nil || !d2.Idempotent {
		t.Fatalf("expected idempotent dismiss replay, got (%+v, %v)", d2, err)
	}
	if _, err := svc.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: p2.ApprovalID}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict approving dismissed card, got %v", err)
	}

	// 3) Expired pending card refuses approval and persists expired.
	p3, err := svc.RequestApproval(ctx, domainmcp.ApprovalRequest{
		ProjectID:         "proj-1",
		ThreadID:          "thread-1",
		BotID:             "assistant",
		ToolName:          domainmcp.ToolWorktreeDelete,
		CanonicalArgsJSON: argsWT,
		BindingHash:       hashWT,
		CreatedAt:         now,
		ExpiresAt:         now.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("RequestApproval exp: %v", err)
	}
	now = now.Add(10 * time.Minute)
	if _, err := svc.Approve(ctx, appapprovals.ApproveRequest{ApprovalID: p3.ApprovalID}); !errors.Is(err, domain.ErrExpired) {
		t.Fatalf("expected ErrExpired, got %v", err)
	}
	got3, err := svc.GetApproval(ctx, p3.ApprovalID)
	if err != nil || got3.Status != domain.StatusExpired {
		t.Fatalf("expected persisted expired status, got (%+v, %v)", got3, err)
	}
}

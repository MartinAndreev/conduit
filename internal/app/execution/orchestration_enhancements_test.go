package execution_test

import (
	"context"
	"sync"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domainmcp "github.com/MartinAndreev/conduit/internal/mcp"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	"github.com/MartinAndreev/conduit/internal/sessions/provider"
)

func TestClassifyRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)

	rl := appexec.ClassifyRateLimit("claude", "HTTP 429 rate_limit_exceeded; resets at 2026-12-24T20:30:00Z", "native_turn_error", now)
	if !rl.Limited || rl.Code != "rate_limited" {
		t.Fatalf("expected rate_limited, got %+v", rl)
	}
	if rl.ResetsAt == nil || rl.ResetsAt.Format(time.RFC3339) != "2026-12-24T20:30:00Z" {
		t.Fatalf("expected parsed resets_at 20:30Z, got %+v", rl.ResetsAt)
	}
	if rl.RetryAfterSeconds != 5400 {
		t.Fatalf("expected 5400s retry_after, got %d", rl.RetryAfterSeconds)
	}

	rl2 := appexec.ClassifyRateLimit("codex", "Weekly usage limit reached, resets in 2h 15m", "", now)
	if !rl2.Limited || rl2.Code != "quota_exhausted" || rl2.RetryAfterSeconds != (2*3600+15*60) {
		t.Fatalf("expected quota_exhausted with 2h15m retry, got %+v", rl2)
	}

	rl3 := appexec.ClassifyRateLimit("opencode", "ordinary syntax error in main.go", "", now)
	if rl3.Limited {
		t.Fatalf("expected non-rate-limit error to return Limited=false, got %+v", rl3)
	}
}

type fakeApprovalCreator struct {
	mu       sync.Mutex
	created  []domainmcp.ApprovalRequest
	nextID   string
	notifyCh chan string
}

func (f *fakeApprovalCreator) RequestApproval(_ context.Context, req domainmcp.ApprovalRequest) (domainmcp.ApprovalPending, error) {
	f.mu.Lock()
	f.created = append(f.created, req)
	id := f.nextID
	if id == "" {
		id = "apr_perm_1"
	}
	f.mu.Unlock()
	if f.notifyCh != nil {
		f.notifyCh <- id
	}
	return domainmcp.ApprovalPending{ApprovalID: id, Status: "pending_approval"}, nil
}

type recordingPermSession struct {
	provider.Session
	mu   sync.Mutex
	resp []provider.PermissionResponse
	done chan provider.PermissionDecision
}

func (s *recordingPermSession) Ref() provider.SessionRef {
	return provider.SessionRef{AdapterSessionID: "sess-perm-1"}
}

func (s *recordingPermSession) RespondPermission(_ context.Context, r provider.PermissionResponse) (provider.DeliveryReceipt, error) {
	s.mu.Lock()
	s.resp = append(s.resp, r)
	s.mu.Unlock()
	if s.done != nil {
		s.done <- r.Decision
	}
	return provider.DeliveryReceipt{RequestID: r.RequestID, Disposition: provider.DeliveryTransportAccepted}, nil
}

func TestPermissionBridgeApproveAndDismissRoundTrip(t *testing.T) {
	createdCh := make(chan string, 2)
	creator := &fakeApprovalCreator{nextID: "apr_allow_1", notifyCh: createdCh}
	bridge := appexec.NewPermissionBridge(creator)
	bridge.WaitTimeout = 2 * time.Second

	// 1. Approve flow via ApprovalActionExecutor -> PermissionAllowOnce
	sess1 := &recordingPermSession{done: make(chan provider.PermissionDecision, 1)}
	go bridge.HandlePermissionRequest(context.Background(), sess1, appexec.RunTurnRequest{
		ProjectID: "proj_1",
		ThreadID:  "thr_1",
		BotID:     "coder",
	}, provider.PermissionRequestedEvent{
		PermissionID: "perm_1",
		Scope:        provider.PermissionScope{Kind: provider.PermissionScopeProcess, Resource: "rm -rf build"},
		Rationale:    "Clean build dir",
	})

	approvalID := <-createdCh
	exec := bridge.ApprovalActionExecutor()
	if _, err := exec.ExecuteApprovedAction(context.Background(), domainapprovals.ApprovalCard{ID: approvalID}); err != nil {
		t.Fatalf("ExecuteApprovedAction: %v", err)
	}
	select {
	case dec := <-sess1.done:
		if dec != provider.PermissionAllowOnce {
			t.Fatalf("expected PermissionAllowOnce, got %q", dec)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for RespondPermission(allow)")
	}

	// 2. Dismiss flow via ResolveApproval(false) -> PermissionDenyOnce
	creator.nextID = "apr_deny_2"
	sess2 := &recordingPermSession{done: make(chan provider.PermissionDecision, 1)}
	go bridge.HandlePermissionRequest(context.Background(), sess2, appexec.RunTurnRequest{
		ProjectID: "proj_1",
		ThreadID:  "thr_1",
		BotID:     "coder",
	}, provider.PermissionRequestedEvent{
		PermissionID: "perm_2",
		Scope:        provider.PermissionScope{Kind: provider.PermissionScopeFilesystem, Resource: ".env"},
		Rationale:    "Modify env",
	})

	denyID := <-createdCh
	if !bridge.ResolveApproval(denyID, false) {
		t.Fatalf("expected ResolveApproval(false) to match active waiter")
	}
	select {
	case dec := <-sess2.done:
		if dec != provider.PermissionDenyOnce {
			t.Fatalf("expected PermissionDenyOnce, got %q", dec)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for RespondPermission(deny)")
	}
}

type fakeTelemetryStore struct {
	mu     sync.Mutex
	events []projectstate.TelemetryEvent
}

func (f *fakeTelemetryStore) Record(_ context.Context, ev projectstate.TelemetryEvent) (projectstate.TelemetryEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, ev)
	return ev, nil
}

func TestSessionPoolReuseAndEviction(t *testing.T) {
	pool := appexec.NewSessionPool(5 * time.Minute)
	key := appexec.SessionPoolKey{
		ConversationID: "conv_1",
		ProjectID:      "proj_1",
		ThreadID:       "thr_1",
		BotID:          "coder",
		WorkspaceDir:   "/tmp/ws",
		HarnessID:      "claude",
		ModelID:        "claude-sonnet-4-6",
	}

	closed := 0
	entry := &appexec.PooledSession{
		Key:        key,
		SessionID:  "sess_1",
		Assignment: provider.AssignmentRef{RunID: "run_1", AttemptID: "att_1", AssignmentID: "asgn_1", Revision: 1},
		CloseFunc:  func() { closed++ },
	}
	pool.RegisterActive(entry)
	if pool.HasIdle(key) {
		t.Fatalf("active busy session must not report HasIdle=true")
	}

	// Release reusable -> idle in pool.
	pool.Release(entry, true)
	if !pool.HasIdle(key) || pool.Size() != 1 {
		t.Fatalf("expected 1 idle pooled session")
	}

	// Checkout keeps the stored revision; only an advanced Steer moves it.
	checked, ok := pool.CheckoutIdle(key)
	if !ok || checked != entry || checked.Assignment.Revision != 1 {
		t.Fatalf("expected warm checkout with revision 1, got ok=%v entry=%+v", ok, checked)
	}

	// Release non-reusable evicts and closes.
	pool.Release(checked, false)
	if pool.Size() != 0 || closed != 1 {
		t.Fatalf("expected eviction + 1 close, got size=%d closed=%d", pool.Size(), closed)
	}

	// Register again and evict by conversation.
	entry2 := &appexec.PooledSession{Key: key, SessionID: "sess_2", CloseFunc: func() { closed++ }}
	pool.RegisterActive(entry2)
	pool.Release(entry2, true)
	if n := pool.EvictConversation("conv_1"); n != 1 || closed != 2 || pool.Size() != 0 {
		t.Fatalf("expected EvictConversation=1 closed=2 size=0, got n=%d closed=%d size=%d", n, closed, pool.Size())
	}
}

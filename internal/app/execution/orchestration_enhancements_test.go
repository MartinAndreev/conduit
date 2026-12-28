package execution_test

import (
	"context"
	"sync"
	"testing"
	"time"

	appexec "github.com/MartinAndreev/conduit/internal/app/execution"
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

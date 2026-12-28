package watchers_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	appwatchers "github.com/MartinAndreev/conduit/internal/app/watchers"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/watchers"
)

type fakeChatWake struct {
	mu     sync.Mutex
	paused bool
	wakes  []string
}

func (f *fakeChatWake) WakeBot(_ context.Context, projectID, threadID, targetBotID, prompt string) error {
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		f.wakes = append(f.wakes, projectID+":"+threadID+":"+targetBotID+":"+prompt)
		return nil
	})
	return nil
}

func (f *fakeChatWake) IsThreadPaused(_ context.Context, _, _ string) bool {
	var p bool
	_ = lockscope.WithMutexLock(&f.mu, func() error {
		p = f.paused
		return nil
	})
	return p
}

type fakePRCI struct {
	state   string
	summary string
}

func (f *fakePRCI) CheckPRCI(_ context.Context, _, _ string, _ int) (string, string, error) {
	return f.state, f.summary, nil
}

func TestWatchersTimerAndPRCILifecycle(t *testing.T) {
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	chat := &fakeChatWake{}
	prci := &fakePRCI{state: "pending", summary: "running"}
	var events []string

	svc := appwatchers.NewService(appwatchers.Config{
		DataDir:        t.TempDir(),
		Chat:           chat,
		PRCI:           prci,
		Now:            func() time.Time { return now },
		PRPollInterval: time.Second,
		PublishLive:    func(kind string, _ any) { events = append(events, kind) },
	})

	ctx := context.Background()
	wTimer, err := svc.Create(ctx, appwatchers.CreateRequest{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "coder",
		Kind:             domain.KindTimer,
		DelaySeconds:     30,
		Prompt:           "Check deploy status",
	})
	if err != nil {
		t.Fatalf("create timer watcher: %v", err)
	}

	wPR, err := svc.Create(ctx, appwatchers.CreateRequest{
		ProjectID:        "proj_1",
		ThreadID:         "thr_1",
		RequestedByBotID: "reviewer",
		Kind:             domain.KindPRCI,
		PRNumber:         44,
		CICondition:      domain.CIFinished,
		Prompt:           "Review PR #44 CI outcome",
	})
	if err != nil {
		t.Fatalf("create PR CI watcher: %v", err)
	}

	// Not due yet, PR still pending.
	svc.Tick(ctx)
	if len(chat.wakes) != 0 {
		t.Fatalf("expected 0 wakes before due, got %d", len(chat.wakes))
	}

	// Advance time past timer and flip PR CI to failing while thread is paused.
	now = now.Add(45 * time.Second)
	prci.state = "failing"
	prci.summary = "unit tests failed"
	chat.paused = true
	svc.Tick(ctx)
	if len(chat.wakes) != 0 {
		t.Fatalf("expected paused thread to hold watchers, got %d wakes", len(chat.wakes))
	}

	// Unpause thread -> both held watchers fire once and wake their bots.
	chat.paused = false
	svc.OnThreadResumed(ctx, "proj_1", "thr_1")
	if len(chat.wakes) != 2 {
		t.Fatalf("expected 2 wakes on resume, got %d (%v)", len(chat.wakes), chat.wakes)
	}
	if !strings.Contains(strings.Join(chat.wakes, "\n"), "Check deploy status") {
		t.Fatalf("missing timer prompt in wakes: %v", chat.wakes)
	}
	if !strings.Contains(strings.Join(chat.wakes, "\n"), "PR #44 CI failing") {
		t.Fatalf("missing PR CI summary in wakes: %v", chat.wakes)
	}
	// Open list is now empty (strictly one-shot).
	if open := svc.List("proj_1", "thr_1", false); len(open) != 0 {
		t.Fatalf("expected 0 open watchers after firing, got %d (%s, %s)", len(open), wTimer.ID, wPR.ID)
	}
}

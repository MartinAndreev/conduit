//go:build unix

package terminal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	domain "github.com/MartinAndreev/conduit/internal/terminal"
)

type staticProjectResolver struct {
	roots map[string]string
}

func (r staticProjectResolver) ResolveProjectPath(_ context.Context, projectID string) (string, error) {
	if p, ok := r.roots[projectID]; ok {
		return p, nil
	}
	return "", os.ErrNotExist
}

func waitForOutputContains(t *testing.T, svc *Service, id domain.ID, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap, err := svc.ReadOutput(context.Background(), ReadOutputRequest{
			TerminalID: id,
			Actor:      domain.ActorHuman,
		})
		if err == nil && strings.Contains(snap.Content, needle) {
			return snap.Content
		}
		time.Sleep(40 * time.Millisecond)
	}
	snap, _ := svc.ReadOutput(context.Background(), ReadOutputRequest{TerminalID: id, Actor: domain.ActorHuman})
	t.Fatalf("timed out waiting for %q in terminal %s output; got:\n%s", needle, id, snap.Content)
	return ""
}

func TestMultiTabPTYStreamingBotFencingAndZeroLeakCleanup(t *testing.T) {
	wtA := t.TempDir()
	wtB := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wtA, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	svc := NewService(Config{
		Projects: staticProjectResolver{
			roots: map[string]string{
				"proj-a": wtA,
				"proj-b": wtB,
			},
		},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	// 1. Open two tabs in proj-a (e.g. dev-server + tests) and one tab in proj-b.
	tab1, err := svc.CreateTerminal(context.Background(), CreateRequest{
		ProjectID:  "proj-a",
		ThreadID:   "thr-1",
		WorktreeID: "wt-a",
		Name:       "dev-server",
		Shell:      "/bin/sh",
	})
	if err != nil {
		t.Fatalf("CreateTerminal tab1: %v", err)
	}
	tab2, err := svc.CreateTerminal(context.Background(), CreateRequest{
		ProjectID:  "proj-a",
		ThreadID:   "thr-1",
		WorktreeID: "wt-a",
		Name:       "tests",
		Cwd:        "sub",
		Shell:      "/bin/sh",
		OwnerActor: domain.ActorBot,
	})
	if err != nil {
		t.Fatalf("CreateTerminal tab2: %v", err)
	}
	tabB, err := svc.CreateTerminal(context.Background(), CreateRequest{
		ProjectID:  "proj-b",
		ThreadID:   "thr-2",
		WorktreeID: "wt-b",
		Shell:      "/bin/sh",
		OwnerActor: domain.ActorBot,
	})
	if err != nil {
		t.Fatalf("CreateTerminal tabB: %v", err)
	}

	if got := svc.ListTerminals(context.Background(), ListFilter{ProjectID: "proj-a", WorktreeID: "wt-a"}); len(got) != 2 {
		t.Fatalf("expected 2 tabs in proj-a/wt-a, got %d", len(got))
	}

	// 2. Verify interactive write + live subscriber stream + Resize.
	sub, err := svc.Subscribe(tab1.ID)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Unsubscribe()

	if _, err := svc.ResizeTerminal(context.Background(), ResizeRequest{TerminalID: tab1.ID, Cols: 100, Rows: 30}); err != nil {
		t.Fatalf("ResizeTerminal: %v", err)
	}
	if _, err := svc.WriteInput(context.Background(), WriteInputRequest{
		TerminalID: tab1.ID,
		Data:       "echo CONDUIT_PTY_HELLO_1\n",
		Actor:      domain.ActorHuman,
	}); err != nil {
		t.Fatalf("WriteInput human: %v", err)
	}
	waitForOutputContains(t, svc, tab1.ID, "CONDUIT_PTY_HELLO_1", 3*time.Second)

	// 3. Verify bot access rules: same project+worktree allowed when shared, cross-project denied, unshared denied.
	if _, err := svc.WriteInput(context.Background(), WriteInputRequest{
		TerminalID: tab2.ID,
		Data:       "echo CONDUIT_BOT_OK\n",
		Actor:      domain.ActorBot,
		BotID:      "coder",
		ProjectID:  "proj-a",
		WorktreeID: "wt-a",
	}); err != nil {
		t.Fatalf("expected shared bot write to succeed: %v", err)
	}
	waitForOutputContains(t, svc, tab2.ID, "CONDUIT_BOT_OK", 3*time.Second)

	if _, err := svc.WriteInput(context.Background(), WriteInputRequest{
		TerminalID: tabB.ID,
		Data:       "echo nope\n",
		Actor:      domain.ActorBot,
		BotID:      "coder",
		ProjectID:  "proj-a",
		WorktreeID: "wt-a",
	}); !errors.Is(err, domain.ErrCrossProjectAccess) {
		t.Fatalf("expected ErrCrossProjectAccess, got %v", err)
	}

	disabled := false
	if _, err := svc.UpdateTerminal(context.Background(), UpdateRequest{
		TerminalID:     tab2.ID,
		SharedWithBots: &disabled,
	}); err != nil {
		t.Fatalf("UpdateTerminal disable sharing: %v", err)
	}
	if _, err := svc.ReadOutput(context.Background(), ReadOutputRequest{
		TerminalID: tab2.ID,
		Actor:      domain.ActorBot,
		ProjectID:  "proj-a",
		WorktreeID: "wt-a",
	}); !errors.Is(err, domain.ErrBotAccessDenied) {
		t.Fatalf("expected ErrBotAccessDenied after disabling sharing, got %v", err)
	}

	// 4. Spawn a long-lived child process inside tab1, close tab1, and assert zero leaked processes.
	if _, err := svc.WriteInput(context.Background(), WriteInputRequest{
		TerminalID: tab1.ID,
		Data:       "sleep 60 &\necho CHILD_STARTED\n",
		Actor:      domain.ActorHuman,
	}); err != nil {
		t.Fatalf("WriteInput sleep: %v", err)
	}
	waitForOutputContains(t, svc, tab1.ID, "CHILD_STARTED", 3*time.Second)

	closeCtx, cancelClose := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelClose()
	if err := svc.CloseTerminal(closeCtx, tab1.ID); err != nil {
		t.Fatalf("CloseTerminal tab1: %v", err)
	}
	// Process group -tab1.PID must no longer exist (ESRCH).
	if err := syscall.Kill(-tab1.PID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("expected process group -%d to be reaped (ESRCH), got %v", tab1.PID, err)
	}

	// 5. Shutdown drains all remaining tabs (tab2 + tabB) with zero leaked PIDs.
	shutCtx, cancelShut := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelShut()
	if err := svc.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, pid := range []int{tab2.PID, tabB.PID} {
		if err := syscall.Kill(-pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("expected process group -%d to be reaped on shutdown (ESRCH), got %v", pid, err)
		}
	}
}

//go:build unix

package terminal_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appterminal "github.com/MartinAndreev/conduit/internal/app/terminal"
	domain "github.com/MartinAndreev/conduit/internal/terminal"
)

type stubRootResolver struct{ path string }

func (r stubRootResolver) ResolveProjectPath(context.Context, string) (string, error) {
	return r.path, nil
}

func TestBotCannotWriteToHumanTerminalAndBotPTYScrubsEnv(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-super-secret-leak-check")
	t.Setenv("CONDUIT_SECRET_TOKEN", "conduit-secret-leak-check")

	workDir := t.TempDir()
	svc := appterminal.NewService(appterminal.Config{
		Projects: stubRootResolver{path: workDir},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	// 1. Human opens a tab (even with SharedWithBots=true) -> bot write MUST be denied!
	shared := true
	humanTab, err := svc.CreateTerminal(context.Background(), appterminal.CreateRequest{
		ProjectID:      "proj-1",
		Name:           "human-shell",
		OwnerActor:     domain.ActorHuman,
		SharedWithBots: &shared,
	})
	if err != nil {
		t.Fatalf("CreateTerminal human: %v", err)
	}
	_, err = svc.WriteInput(context.Background(), appterminal.WriteInputRequest{
		TerminalID: humanTab.ID,
		Data:       "echo hijack\n",
		Actor:      domain.ActorBot,
		BotID:      "coder",
		ProjectID:  "proj-1",
	})
	if !errors.Is(err, domain.ErrBotAccessDenied) {
		t.Fatalf("S5 regression: bot write into human tab returned %v, want ErrBotAccessDenied", err)
	}

	// 2. Bot-owned tab scrubs sensitive environment variables.
	botTab, err := svc.CreateTerminal(context.Background(), appterminal.CreateRequest{
		ProjectID:      "proj-1",
		Name:           "bot-shell",
		OwnerActor:     domain.ActorBot,
		SharedWithBots: &shared,
	})
	if err != nil {
		t.Fatalf("CreateTerminal bot: %v", err)
	}
	if _, err := svc.WriteInput(context.Background(), appterminal.WriteInputRequest{
		TerminalID: botTab.ID,
		Data:       "echo CHECK_OPENAI=${OPENAI_API_KEY:-EMPTY} CHECK_CONDUIT=${CONDUIT_SECRET_TOKEN:-EMPTY}\n",
		Actor:      domain.ActorBot,
		BotID:      "coder",
		ProjectID:  "proj-1",
	}); err != nil {
		t.Fatalf("WriteInput bot: %v", err)
	}
	time.Sleep(450 * time.Millisecond)
	snap, err := svc.ReadOutput(context.Background(), appterminal.ReadOutputRequest{
		TerminalID: botTab.ID,
		Actor:      domain.ActorBot,
		ProjectID:  "proj-1",
	})
	if err != nil {
		t.Fatalf("ReadOutput bot: %v", err)
	}
	if strings.Contains(snap.Content, "sk-super-secret-leak-check") || strings.Contains(snap.Content, "conduit-secret-leak-check") {
		t.Fatalf("S5 regression: bot PTY leaked scrubbed env secret: %q", snap.Content)
	}
}

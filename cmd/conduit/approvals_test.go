package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	domainassistant "github.com/MartinAndreev/conduit/internal/assistant"
)

func TestCLIApprovalsNotificationsAndAssistantCommands(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	run := func(args ...string) (int, string, string) {
		var out, errBuf bytes.Buffer
		deps := cliDeps{
			stdout:  &out,
			stderr:  &errBuf,
			homeDir: func() (string, error) { return home, nil },
		}
		code := deps.dispatch(ctx, args)
		return code, out.String(), errBuf.String()
	}

	code, stdout, stderr := run("assistant", "defer",
		"--project", "proj-cli",
		"--thread", "thread-cli",
		"--trigger", "after_bot_turn",
		"--after-bot", "coder",
		"--target-bot", "reviewer",
		"--prompt", "Review CLI patch",
	)
	if code != 0 {
		t.Fatalf("assistant defer failed (code=%d): %s", code, stderr)
	}
	var task domainassistant.DeferredTask
	if err := json.Unmarshal([]byte(stdout), &task); err != nil {
		t.Fatalf("decode deferred task: %v (%s)", err, stdout)
	}
	if task.ID == "" || task.Status != domainassistant.StatusPending {
		t.Fatalf("unexpected task: %+v", task)
	}

	code, stdout, stderr = run("assistant", "cancel", "--id", task.ID, "--reason", "done")
	if code != 0 {
		t.Fatalf("assistant cancel failed (code=%d): %s", code, stderr)
	}
	var cancelled domainassistant.DeferredTask
	if err := json.Unmarshal([]byte(stdout), &cancelled); err != nil || cancelled.Status != domainassistant.StatusCancelled {
		t.Fatalf("expected cancelled task, got (%+v, %v)", cancelled, err)
	}

	if code, _, stderr := run("approvals", "list"); code != 0 {
		t.Fatalf("approvals list failed (code=%d): %s", code, stderr)
	}
	if code, _, stderr := run("notifications", "list"); code != 0 {
		t.Fatalf("notifications list failed (code=%d): %s", code, stderr)
	}
}

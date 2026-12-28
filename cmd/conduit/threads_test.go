package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	appthreads "github.com/MartinAndreev/conduit/internal/app/threads"
	domainthreads "github.com/MartinAndreev/conduit/internal/threads"
)

func initCLIGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@conduit.local"},
		{"config", "user.name", "Conduit Test"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("cli test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	return dir
}

func TestCLIThreadsAndWorktreesWorkflow(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	repo := initCLIGitRepo(t)

	runCLI := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		deps := cliDeps{
			stdout:  &stdout,
			stderr:  &stderr,
			homeDir: func() (string, error) { return home, nil },
		}
		code := deps.dispatch(ctx, args)
		return code, stdout.String(), stderr.String()
	}

	// Create free thread.
	code, out, errOut := runCLI("threads", "create", "--project", "proj_cli", "--title", "CLI Thread", "--json")
	if code != 0 {
		t.Fatalf("threads create failed (%d): %s", code, errOut)
	}
	var created appthreads.ThreadDetail
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("decode create output: %v\n%s", err, out)
	}
	if created.Thread.Kind != domainthreads.ThreadKindFree {
		t.Fatalf("expected free thread, got %+v", created.Thread)
	}

	// Promote to task with integration worktree.
	code, out, errOut = runCLI("threads", "promote", "--project", "proj_cli", "--thread", created.Thread.ID, "--repo", repo, "--json")
	if code != 0 {
		t.Fatalf("threads promote failed (%d): %s", code, errOut)
	}
	var promoted appthreads.PromoteThreadResult
	if err := json.Unmarshal([]byte(out), &promoted); err != nil {
		t.Fatalf("decode promote output: %v\n%s", err, out)
	}
	if promoted.Detail.Thread.IntegrationWorktreeID == "" {
		t.Fatalf("expected integration worktree id after promote: %+v", promoted)
	}

	// Create child worktree and reconcile.
	code, _, errOut = runCLI("worktrees", "create", "--project", "proj_cli", "--thread", created.Thread.ID, "--role", "child", "--bot", "coder", "--repo", repo, "--json")
	if code != 0 {
		t.Fatalf("worktrees create child failed (%d): %s", code, errOut)
	}
	code, out, errOut = runCLI("worktrees", "reconcile", "--project", "proj_cli", "--repo", repo, "--json")
	if code != 0 {
		t.Fatalf("worktrees reconcile failed (%d): %s", code, errOut)
	}
	var rep appthreads.ReconcileReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("decode reconcile output: %v\n%s", err, out)
	}
	if rep.Checked != 2 || rep.Available != 2 {
		t.Fatalf("reconcile report = %+v, want checked=2 available=2", rep)
	}
}

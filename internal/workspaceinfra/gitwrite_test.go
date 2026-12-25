package workspaceinfra

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGitWriteStageUnstageCommitAndPathContainment(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(cleanGitEnv(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	adapter := GitDiffAdapter{}

	// Path traversal must be denied.
	if err := adapter.Stage(ctx, repo, []string{"../escape.txt"}, false); err == nil {
		t.Fatal("expected path containment error for ../escape.txt")
	}

	// Stage, verify staged, unstage, re-stage, and commit.
	if err := adapter.Stage(ctx, repo, []string{"hello.txt"}, false); err != nil {
		t.Fatalf("Stage failed: %v", err)
	}
	summary, err := adapter.ListChanges(ctx, repo)
	if err != nil {
		t.Fatalf("ListChanges failed: %v", err)
	}
	if len(summary.Changes) != 1 || !summary.Changes[0].Staged {
		t.Fatalf("expected hello.txt staged, got %+v", summary.Changes)
	}

	if err := adapter.Unstage(ctx, repo, []string{"hello.txt"}, false); err != nil {
		t.Fatalf("Unstage failed: %v", err)
	}
	summary, _ = adapter.ListChanges(ctx, repo)
	if len(summary.Changes) != 1 || summary.Changes[0].Staged {
		t.Fatalf("expected hello.txt unstaged, got %+v", summary.Changes)
	}

	if err := adapter.Stage(ctx, repo, nil, true); err != nil {
		t.Fatalf("Stage all failed: %v", err)
	}
	commitRes, err := adapter.Commit(ctx, repo, "initial commit")
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if commitRes.CommitSHA == "" {
		t.Fatal("expected non-empty CommitSHA")
	}

	summary, _ = adapter.ListChanges(ctx, repo)
	if len(summary.Changes) != 0 {
		t.Fatalf("expected clean working tree after commit, got %+v", summary.Changes)
	}
}

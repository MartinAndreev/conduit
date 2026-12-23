package workspaceinfra

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspace/rules"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(cleanGitEnv(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Conduit\nhello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "app.go"), []byte("package internal\n\nfunc Hello() string { return \"hi\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "initial")
	return dir
}

func TestFSAdapterListAndReadContainment(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(repo, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	fsAdapter := FSAdapter{}
	tree, err := fsAdapter.ListTree(ctx, repo, "", 3)
	if err != nil {
		t.Fatalf("ListTree failed: %v", err)
	}
	if len(tree.Entries) < 2 {
		t.Fatalf("expected at least 2 entries, got %d", len(tree.Entries))
	}
	// Directories must sort before files; .git and outside symlinks must be excluded.
	if tree.Entries[0].Kind != workspace.EntryDir || tree.Entries[0].Name != "internal" {
		t.Fatalf("expected internal dir first, got %+v", tree.Entries[0])
	}
	for _, e := range tree.Entries {
		if e.Name == ".git" || e.Name == "escape.txt" {
			t.Fatalf("disallowed entry leaked into tree: %s", e.Name)
		}
	}

	fc, err := fsAdapter.ReadFile(ctx, repo, "internal/app.go")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if fc.Preview != rules.PreviewText || fc.Language != "go" || !strings.Contains(fc.Content, "func Hello") {
		t.Fatalf("unexpected file content: %+v", fc)
	}

	if _, err := fsAdapter.ReadFile(ctx, repo, "../escape.txt"); !errors.Is(err, workspace.ErrPathDenied) {
		t.Fatalf("expected ErrPathDenied for traversal, got %v", err)
	}
	if _, err := fsAdapter.ReadFile(ctx, repo, "escape.txt"); !errors.Is(err, workspace.ErrPathDenied) {
		t.Fatalf("expected ErrPathDenied for symlink escape, got %v", err)
	}
}

func TestGitDiffAdapterChangesAndDiff(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	// Modify tracked file and add an untracked file.
	if err := os.WriteFile(filepath.Join(repo, "internal", "app.go"), []byte("package internal\n\nfunc Hello() string { return \"conduit\" }\nfunc Bye() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "notes.md"), []byte("line 1\nline 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	gitAdapter := GitDiffAdapter{}
	summary, err := gitAdapter.ListChanges(ctx, repo)
	if err != nil {
		t.Fatalf("ListChanges failed: %v", err)
	}
	if !summary.IsGitRepo || summary.Branch != "main" {
		t.Fatalf("unexpected summary header: %+v", summary)
	}
	if len(summary.Changes) != 2 {
		t.Fatalf("expected 2 changes, got %+v", summary.Changes)
	}

	diff, err := gitAdapter.ReadFileDiff(ctx, repo, "internal/app.go")
	if err != nil {
		t.Fatalf("ReadFileDiff tracked failed: %v", err)
	}
	if diff.Status != workspace.StatusModified || diff.Additions < 2 || diff.Deletions < 1 || len(diff.Hunks) == 0 {
		t.Fatalf("unexpected tracked diff: %+v", diff)
	}

	untrackedDiff, err := gitAdapter.ReadFileDiff(ctx, repo, "notes.md")
	if err != nil {
		t.Fatalf("ReadFileDiff untracked failed: %v", err)
	}
	if untrackedDiff.Status != workspace.StatusUntracked || untrackedDiff.Additions != 2 || len(untrackedDiff.Hunks) != 1 {
		t.Fatalf("unexpected untracked diff: %+v", untrackedDiff)
	}
}

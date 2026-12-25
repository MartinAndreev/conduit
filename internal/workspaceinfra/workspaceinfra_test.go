package workspaceinfra

import (
	"context"
	"errors"
	"fmt"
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

func TestFSAdapterBreadthFirstPreservesRootFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// Create an alphabetically-early huge directory that exceeds MaxTreeEntries,
	// plus a late directory and root files. BFS must never drop root entries!
	if err := os.MkdirAll(filepath.Join(dir, "aaa_huge"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		name := filepath.Join(dir, "aaa_huge", fmt.Sprintf("f_%02d.txt", i))
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "zzz_src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zzz_src", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsAdapter := FSAdapter{MaxTreeEntries: 15}
	tree, err := fsAdapter.ListTree(ctx, dir, "", 4)
	if err != nil {
		t.Fatalf("ListTree: %v", err)
	}
	seen := map[string]bool{}
	for _, e := range tree.Entries {
		seen[e.Name] = true
	}
	for _, want := range []string{"aaa_huge", "zzz_src", "package.json", "README.md"} {
		if !seen[want] {
			t.Fatalf("expected root entry %q to survive BFS budget, got %+v", want, seen)
		}
	}
	if !tree.Truncated {
		t.Fatalf("expected tree.Truncated=true when total nested files exceed MaxTreeEntries")
	}

	// Lazy-loading a subdirectory by relPath must return its direct files.
	sub, err := fsAdapter.ListTree(ctx, dir, "zzz_src", 2)
	if err != nil {
		t.Fatalf("ListTree subdir: %v", err)
	}
	if len(sub.Entries) != 1 || sub.Entries[0].Path != "zzz_src/main.go" {
		t.Fatalf("unexpected subdir listing: %+v", sub.Entries)
	}
}

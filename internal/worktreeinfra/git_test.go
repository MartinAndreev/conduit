package worktreeinfra_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MartinAndreev/conduit/internal/threads"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@conduit.local")
	run("config", "user.name", "Conduit Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Conduit Test\nline 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial commit")
	return dir
}

func gitCommitFile(t *testing.T, dir, relPath, content, msg string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", relPath},
		{"commit", "-m", msg},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s: %v\n%s", args, dir, err, string(out))
		}
	}
}

func TestCanonicalizeMacOSSymlinkAliasAndTargetPath(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	realDir := filepath.Join(base, "real-root")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "var-alias")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	canonReal, err := worktreeinfra.CanonicalizeExistingPath(ctx, realDir)
	if err != nil {
		t.Fatal(err)
	}
	canonLink, err := worktreeinfra.CanonicalizeExistingPath(ctx, linkDir)
	if err != nil {
		t.Fatal(err)
	}
	if canonLink != canonReal {
		t.Fatalf("symlink alias mismatch: link=%q real=%q", canonLink, canonReal)
	}

	// Non-existent nested target under symlink resolves to the same canonical prefix.
	targetViaLink, err := worktreeinfra.CanonicalizeTargetPath(ctx, filepath.Join(linkDir, "wt", "child-a"))
	if err != nil {
		t.Fatal(err)
	}
	wantTarget := filepath.Join(canonReal, "wt", "child-a")
	if targetViaLink != wantTarget {
		t.Fatalf("CanonicalizeTargetPath = %q, want %q", targetViaLink, wantTarget)
	}

	if runtime.GOOS == "darwin" && strings.HasPrefix(base, "/var/") {
		if !strings.HasPrefix(canonReal, "/private/var/") {
			t.Fatalf("expected macOS /var alias to canonicalize under /private/var/, got %q", canonReal)
		}
	}
}

func TestBuildWorktreePathLayouts(t *testing.T) {
	pHome, err := worktreeinfra.BuildWorktreePath("/home/u/.conduit", "proj_1", "/work/my-repo", "feat-auth", threads.ProjectWorktreePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pHome, filepath.Join("/home/u/.conduit", "worktrees", "my-repo-")) || !strings.HasSuffix(pHome, "feat-auth") {
		t.Fatalf("conduit_home path = %q", pHome)
	}

	pSib, err := worktreeinfra.BuildWorktreePath("/home/u/.conduit", "proj_1", "/work/my-repo", "feat-auth", threads.ProjectWorktreePolicy{
		LayoutMode: threads.WorktreeLayoutSibling,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSib := filepath.Join("/work", "my-repo-worktrees", "feat-auth")
	if pSib != wantSib {
		t.Fatalf("sibling path = %q, want %q", pSib, wantSib)
	}
}

func TestGitAdapterParallelChildMergeBackAndConflictPreservation(t *testing.T) {
	ctx := context.Background()
	repoDir := initTempGitRepo(t)
	adapter := worktreeinfra.GitAdapter{}

	info, err := adapter.InspectRepo(ctx, repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if info.DefaultBranch != "main" {
		t.Fatalf("DefaultBranch = %q, want main", info.DefaultBranch)
	}

	wtBase := filepath.Join(t.TempDir(), "worktrees")
	intObs, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "integration"),
		BranchName: "conduit/task-1",
		StartPoint: "main",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !intObs.IsValidGitWorktree || intObs.BranchName != "conduit/task-1" || intObs.Dirty {
		t.Fatalf("integration obs = %+v", intObs)
	}

	// Create 2 parallel child worktrees branched from integration HEAD.
	childA, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "child-a"),
		BranchName: threads.BuildBranchName("task-1", "coder-a"),
		StartPoint: intObs.BranchName,
	})
	if err != nil {
		t.Fatal(err)
	}
	childB, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "child-b"),
		BranchName: threads.BuildBranchName("task-1", "coder-b"),
		StartPoint: intObs.BranchName,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Parallel independent edits in different files -> clean merge-back.
	gitCommitFile(t, childA.ResolvedCanonicalPath, "a.txt", "from coder-a\n", "coder-a work")
	gitCommitFile(t, childB.ResolvedCanonicalPath, "b.txt", "from coder-b\n", "coder-b work")

	resA, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childA.BranchName, "merge coder-a")
	if err != nil || !resA.Merged || resA.Conflict {
		t.Fatalf("merge childA = %+v, err=%v", resA, err)
	}
	resB, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childB.BranchName, "merge coder-b")
	if err != nil || !resB.Merged || resB.Conflict {
		t.Fatalf("merge childB = %+v, err=%v", resB, err)
	}

	for _, f := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(intObs.ResolvedCanonicalPath, f)); err != nil {
			t.Fatalf("expected merged file %s in integration worktree: %v", f, err)
		}
	}

	// Now create a conflict: both childA and childB modify README.md differently.
	gitCommitFile(t, childA.ResolvedCanonicalPath, "README.md", "# Changed by coder-a\nline 2\n", "coder-a readme")
	gitCommitFile(t, childB.ResolvedCanonicalPath, "README.md", "# Changed by coder-b\nline 2\n", "coder-b readme")

	resA2, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childA.BranchName, "merge coder-a readme")
	if err != nil || !resA2.Merged {
		t.Fatalf("merge childA readme = %+v, err=%v", resA2, err)
	}
	headBeforeConflict := resA2.NewHeadSHA

	resB2, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childB.BranchName, "merge coder-b readme")
	if err != nil {
		t.Fatalf("conflict merge returned unexpected err: %v", err)
	}
	if resB2.Merged || !resB2.Conflict {
		t.Fatalf("expected conflict result, got %+v", resB2)
	}
	if len(resB2.ConflictFiles) != 1 || resB2.ConflictFiles[0] != "README.md" {
		t.Fatalf("ConflictFiles = %v, want [README.md]", resB2.ConflictFiles)
	}

	// Verify BOTH integration and childB states remained completely intact!
	intAfter, err := adapter.InspectWorktree(ctx, info.CanonicalRoot, intObs.ResolvedCanonicalPath)
	if err != nil {
		t.Fatal(err)
	}
	if intAfter.Dirty || intAfter.HeadCommitSHA != headBeforeConflict {
		t.Fatalf("integration worktree corrupted after conflict abort: %+v (want clean at %s)", intAfter, headBeforeConflict)
	}
	childBAfter, err := adapter.InspectWorktree(ctx, info.CanonicalRoot, childB.ResolvedCanonicalPath)
	if err != nil {
		t.Fatal(err)
	}
	if childBAfter.Dirty || !childBAfter.IsValidGitWorktree {
		t.Fatalf("childB corrupted after conflict: %+v", childBAfter)
	}
	gotB, err := os.ReadFile(filepath.Join(childB.ResolvedCanonicalPath, "README.md"))
	if err != nil || !strings.Contains(string(gotB), "coder-b") {
		t.Fatalf("childB README.md lost: %q, err=%v", string(gotB), err)
	}
}

func TestGitAdapterMergeBranchFastForwardAndBypassesFailingCommitMsgHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell hook test")
	}
	ctx := context.Background()
	repoDir := initTempGitRepo(t)
	adapter := worktreeinfra.GitAdapter{}

	info, err := adapter.InspectRepo(ctx, repoDir)
	if err != nil {
		t.Fatal(err)
	}

	wtBase := filepath.Join(t.TempDir(), "worktrees")
	intObs, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "integration"),
		BranchName: "conduit/hook-task",
		StartPoint: "main",
	})
	if err != nil {
		t.Fatal(err)
	}
	childA, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "child-a"),
		BranchName: threads.BuildBranchName("hook-task", "coder-a"),
		StartPoint: intObs.BranchName,
	})
	if err != nil {
		t.Fatal(err)
	}
	childB, err := adapter.CreateWorktree(ctx, threads.CreateWorktreeSpec{
		RepoRoot:   info.CanonicalRoot,
		TargetPath: filepath.Join(wtBase, "child-b"),
		BranchName: threads.BuildBranchName("hook-task", "coder-b"),
		StartPoint: intObs.BranchName,
	})
	if err != nil {
		t.Fatal(err)
	}

	gitCommitFile(t, childA.ResolvedCanonicalPath, "a.txt", "from a\n", "feat: add a")
	gitCommitFile(t, childB.ResolvedCanonicalPath, "b.txt", "from b\n", "feat: add b")

	childAObs, err := adapter.InspectWorktree(ctx, info.CanonicalRoot, childA.ResolvedCanonicalPath)
	if err != nil {
		t.Fatal(err)
	}

	// Install a failing commit-msg hook (simulating Husky/commitlint failing on
	// linked worktrees that do not have COMMIT_EDITMSG).
	hookPath := filepath.Join(info.CanonicalRoot, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho 'ENOENT: COMMIT_EDITMSG' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Fast-forward case: integration has not diverged, so HEAD matches childA exactly.
	resA, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childA.BranchName, "Merge child branch coder-a")
	if err != nil || !resA.Merged || resA.Conflict {
		t.Fatalf("fast-forward merge failed: res=%+v err=%v", resA, err)
	}
	if resA.NewHeadSHA != childAObs.HeadCommitSHA {
		t.Fatalf("expected fast-forward HEAD %s, got %s", childAObs.HeadCommitSHA, resA.NewHeadSHA)
	}

	// 2. Diverged non-conflicting case: falls back to --no-ff --no-verify and
	// succeeds despite the failing commit-msg hook (never misclassified as conflict).
	resB, err := adapter.MergeBranch(ctx, intObs.ResolvedCanonicalPath, childB.BranchName, "Merge child branch coder-b")
	if err != nil || !resB.Merged || resB.Conflict {
		t.Fatalf("diverged merge with commit-msg hook failed: res=%+v err=%v", resB, err)
	}

	intAfter, err := adapter.InspectWorktree(ctx, info.CanonicalRoot, intObs.ResolvedCanonicalPath)
	if err != nil {
		t.Fatal(err)
	}
	if intAfter.Dirty {
		t.Fatalf("expected clean integration worktree after merge, got %+v", intAfter)
	}
	for _, f := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(intObs.ResolvedCanonicalPath, f)); err != nil {
			t.Fatalf("expected merged file %s in integration worktree: %v", f, err)
		}
	}
}

func TestInspectRepoSaysWhyGitRefuses(t *testing.T) {
	ctx := context.Background()
	if _, err := (worktreeinfra.GitAdapter{}).InspectRepo(ctx, t.TempDir()); !errors.Is(err, threads.ErrNotGitRepository) {
		t.Fatalf("a folder without git: %v", err)
	}
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: /nowhere/at/all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := (worktreeinfra.GitAdapter{}).InspectRepo(ctx, broken)
	if !errors.Is(err, threads.ErrGitFailed) || errors.Is(err, threads.ErrNotGitRepository) || !strings.Contains(err.Error(), "fatal: ") {
		t.Fatalf("a repository that git refuses must keep git's own reason: %v", err)
	}
	_, err = (worktreeinfra.GitAdapter{GitBinary: "no-such-git"}).InspectRepo(ctx, broken)
	if !errors.Is(err, threads.ErrGitFailed) || !strings.Contains(err.Error(), "no-such-git") {
		t.Fatalf("a missing git must be named: %v", err)
	}
}

// Windows stops at 260 characters unless git is told otherwise.
func TestWorktreeWithLongPaths(t *testing.T) {
	ctx := context.Background()
	repo := initTempGitRepo(t)
	file := filepath.Join(strings.Repeat("a", 60), strings.Repeat("b", 60)+".txt")
	if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(file)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, file), []byte("deep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "deep"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	base := t.TempDir()
	branch := "conduit/" + strings.Repeat("c", 100)
	target := filepath.Join(base, strings.Repeat("d", max(20, 210-len(base))))
	git := worktreeinfra.GitAdapter{}
	obs, err := git.CreateWorktree(ctx, threads.CreateWorktreeSpec{RepoRoot: repo, TargetPath: target, BranchName: branch})
	if err != nil {
		t.Fatal(err)
	}
	if !obs.IsValidGitWorktree || obs.Dirty {
		t.Fatalf("the worktree is not whole: %+v", obs)
	}
	if ahead, err := git.CommitsAhead(ctx, target, "main", branch); err != nil || ahead != 0 {
		t.Fatalf("commits ahead: %d, %v", ahead, err)
	}
}

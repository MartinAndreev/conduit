// Package worktreeinfra implements Conduit's Git worktree CLI adapter and
// canonical filesystem path resolution (including macOS /var -> /private/var
// symlink normalization).
package worktreeinfra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/threads"
)

const defaultGitTimeout = 30 * time.Second

// GitAdapter executes bounded, isolated Git CLI commands to manage hybrid
// integration + child worktrees.
type GitAdapter struct {
	GitBinary string
	Timeout   time.Duration
}

var _ threads.GitWorktreePort = GitAdapter{}

func (g GitAdapter) gitBin() string {
	if strings.TrimSpace(g.GitBinary) != "" {
		return g.GitBinary
	}
	return "git"
}

func (g GitAdapter) timeout() time.Duration {
	if g.Timeout > 0 {
		return g.Timeout
	}
	return defaultGitTimeout
}

func (g GitAdapter) CanonicalizeExistingPath(ctx context.Context, path string) (string, error) {
	return CanonicalizeExistingPath(ctx, path)
}

func (g GitAdapter) CanonicalizeTargetPath(ctx context.Context, path string) (string, error) {
	return CanonicalizeTargetPath(ctx, path)
}

// InspectRepo verifies repoPath is a valid Git repository and returns its
// canonical root, current/default branch, and HEAD commit SHA.
func (g GitAdapter) InspectRepo(ctx context.Context, repoPath string) (threads.RepoInfo, error) {
	canon, err := CanonicalizeExistingPath(ctx, repoPath)
	if err != nil {
		return threads.RepoInfo{}, fmt.Errorf("%w: %w", threads.ErrProjectPathNotFound, err)
	}
	topOut, stderr, err := g.runGit(ctx, canon, "rev-parse", "--show-toplevel")
	if err != nil {
		if ctx.Err() == nil && !hasGitMetadata(canon) {
			return threads.RepoInfo{}, fmt.Errorf("%w: %s", threads.ErrNotGitRepository, canon)
		}
		// Git refuses a repository for other reasons too, such as an owner that
		// is not the current user, and says what to do about it.
		return threads.RepoInfo{}, gitFailure(stderr, err)
	}
	topCanon, err := CanonicalizeExistingPath(ctx, strings.TrimSpace(topOut))
	if err != nil {
		return threads.RepoInfo{}, fmt.Errorf("canonicalize repo toplevel: %w", err)
	}
	headSHA, stderr, err := g.runGit(ctx, topCanon, "rev-parse", "--verify", "HEAD")
	if err != nil {
		if _, _, unborn := g.runGit(ctx, topCanon, "symbolic-ref", "HEAD"); unborn == nil && ctx.Err() == nil && !hasRefs(ctx, g, topCanon) {
			return threads.RepoInfo{}, fmt.Errorf("%w: %s", threads.ErrRepositoryHasNoCommits, topCanon)
		}
		return threads.RepoInfo{}, gitFailure(stderr, err)
	}
	branch := ""
	if symOut, _, symErr := g.runGit(ctx, topCanon, "symbolic-ref", "--short", "HEAD"); symErr == nil {
		branch = strings.TrimSpace(symOut)
	}
	if branch == "" {
		branch = strings.TrimSpace(headSHA)
	}
	return threads.RepoInfo{
		CanonicalRoot: topCanon,
		DefaultBranch: branch,
		HeadCommitSHA: strings.TrimSpace(headSHA),
	}, nil
}

func gitFailure(stderr string, err error) error {
	if reason := strings.TrimSpace(stderr); reason != "" {
		return fmt.Errorf("%w: %s: %w", threads.ErrGitFailed, reason, err)
	}
	return fmt.Errorf("%w: %w", threads.ErrGitFailed, err)
}

// hasGitMetadata looks for .git in dir and the folders above it, so it does not
// depend on git being installed or on what it writes.
func hasGitMetadata(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func hasRefs(ctx context.Context, g GitAdapter, dir string) bool {
	out, _, err := g.runGit(ctx, dir, "for-each-ref", "--count=1")
	return err != nil || strings.TrimSpace(out) != ""
}

// CreateWorktree creates a new Git worktree and branch from spec.StartPoint
// (or HEAD when StartPoint is empty) and returns its canonical observation.
func (g GitAdapter) CreateWorktree(ctx context.Context, spec threads.CreateWorktreeSpec) (threads.GitWorktreeObservation, error) {
	if strings.TrimSpace(spec.RepoRoot) == "" || strings.TrimSpace(spec.TargetPath) == "" || strings.TrimSpace(spec.BranchName) == "" {
		return threads.GitWorktreeObservation{}, fmt.Errorf("%w: repo_root, target_path, and branch_name are required", threads.ErrInvalidRequest)
	}
	repoCanon, err := CanonicalizeExistingPath(ctx, spec.RepoRoot)
	if err != nil {
		return threads.GitWorktreeObservation{}, err
	}
	targetCanon, err := CanonicalizeTargetPath(ctx, spec.TargetPath)
	if err != nil {
		return threads.GitWorktreeObservation{}, err
	}
	if err := os.MkdirAll(filepath.Dir(targetCanon), 0o755); err != nil {
		return threads.GitWorktreeObservation{}, fmt.Errorf("create worktree parent directory: %w", err)
	}
	// Re-canonicalize after parent creation so symlink prefixes are guaranteed resolved.
	targetCanon, err = CanonicalizeTargetPath(ctx, targetCanon)
	if err != nil {
		return threads.GitWorktreeObservation{}, err
	}

	args := []string{"worktree", "add", "-b", spec.BranchName, targetCanon}
	if sp := strings.TrimSpace(spec.StartPoint); sp != "" {
		args = append(args, sp)
	}
	if _, stderr, err := g.runGit(ctx, repoCanon, args...); err != nil {
		return threads.GitWorktreeObservation{}, fmt.Errorf("git worktree add %s (%s): %s: %w", spec.BranchName, targetCanon, strings.TrimSpace(stderr), err)
	}
	return g.InspectWorktree(ctx, repoCanon, targetCanon)
}

// InspectWorktree gathers live filesystem, canonical path, git toplevel,
// branch, HEAD SHA, dirty status, and upstream unpushed commit count.
func (g GitAdapter) InspectWorktree(ctx context.Context, repoPath, worktreePath string) (threads.GitWorktreeObservation, error) {
	if err := ctx.Err(); err != nil {
		return threads.GitWorktreeObservation{}, err
	}
	if strings.TrimSpace(worktreePath) == "" {
		return threads.GitWorktreeObservation{}, fmt.Errorf("%w: worktree path is required", threads.ErrInvalidRequest)
	}
	info, statErr := os.Stat(worktreePath)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return threads.GitWorktreeObservation{DirectoryExists: false}, nil
		}
		return threads.GitWorktreeObservation{}, fmt.Errorf("stat worktree %s: %w", worktreePath, statErr)
	}
	if !info.IsDir() {
		return threads.GitWorktreeObservation{DirectoryExists: false}, nil
	}

	canon, err := CanonicalizeExistingPath(ctx, worktreePath)
	if err != nil {
		return threads.GitWorktreeObservation{}, fmt.Errorf("canonicalize worktree path: %w", err)
	}
	obs := threads.GitWorktreeObservation{
		DirectoryExists:       true,
		ResolvedCanonicalPath: canon,
	}

	insideOut, _, err := g.runGit(ctx, canon, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(insideOut) != "true" {
		return obs, nil
	}
	topOut, _, err := g.runGit(ctx, canon, "rev-parse", "--show-toplevel")
	if err != nil {
		return obs, nil
	}
	topCanon, err := CanonicalizeExistingPath(ctx, strings.TrimSpace(topOut))
	if err != nil {
		return obs, nil
	}
	obs.GitToplevelCanonicalPath = topCanon

	// Verify this directory is registered as a worktree of repoPath when repoPath is supplied.
	if strings.TrimSpace(repoPath) != "" {
		listed, listErr := g.ListWorktrees(ctx, repoPath)
		if listErr == nil {
			matched := false
			for _, item := range listed {
				if item.CanonicalPath == canon && !item.Prunable {
					matched = true
					break
				}
			}
			obs.IsValidGitWorktree = matched && topCanon == canon
		}
	} else {
		obs.IsValidGitWorktree = topCanon == canon
	}

	if symOut, _, symErr := g.runGit(ctx, canon, "symbolic-ref", "--short", "HEAD"); symErr == nil {
		obs.BranchName = strings.TrimSpace(symOut)
	}
	if headOut, _, headErr := g.runGit(ctx, canon, "rev-parse", "HEAD"); headErr == nil {
		obs.HeadCommitSHA = strings.TrimSpace(headOut)
	}
	statusOut, _, statusErr := g.runGit(ctx, canon, "status", "--porcelain=v1")
	if statusErr != nil {
		return obs, fmt.Errorf("inspect git status in %s: %w", canon, statusErr)
	}
	obs.Dirty = strings.TrimSpace(statusOut) != ""

	if upOut, _, upErr := g.runGit(ctx, canon, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); upErr == nil && strings.TrimSpace(upOut) != "" {
		obs.HasUpstream = true
		if countOut, _, cntErr := g.runGit(ctx, canon, "rev-list", "--count", "@{u}..HEAD", "--"); cntErr == nil {
			if n, perr := strconv.Atoi(strings.TrimSpace(countOut)); perr == nil && n >= 0 {
				obs.UnpushedCommits = n
			}
		}
	}
	return obs, nil
}

// ListWorktrees parses `git worktree list --porcelain` into canonical entries.
func (g GitAdapter) ListWorktrees(ctx context.Context, repoPath string) ([]threads.GitWorktreeListEntry, error) {
	canonRepo, err := CanonicalizeExistingPath(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	out, stderr, err := g.runGit(ctx, canonRepo, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %s: %w", strings.TrimSpace(stderr), err)
	}

	var entries []threads.GitWorktreeListEntry
	var current *threads.GitWorktreeListEntry
	flush := func() {
		if current == nil {
			return
		}
		if resolved, rerr := CanonicalizeExistingPath(ctx, current.CanonicalPath); rerr == nil {
			current.CanonicalPath = resolved
		} else if resolved, rerr := CanonicalizeTargetPath(ctx, current.CanonicalPath); rerr == nil {
			current.CanonicalPath = resolved
		}
		entries = append(entries, *current)
		current = nil
	}

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			current = &threads.GitWorktreeListEntry{
				CanonicalPath: strings.TrimSpace(strings.TrimPrefix(line, "worktree ")),
			}
		case current == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			current.HeadCommitSHA = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			current.BranchName = strings.TrimPrefix(ref, "refs/heads/")
		case line == "bare":
			current.Bare = true
		case strings.HasPrefix(line, "prunable"):
			current.Prunable = true
		}
	}
	flush()
	return entries, nil
}

// CommitsAhead returns the number of commits reachable from headRef that are
// not reachable from baseRef (`git rev-list --count baseRef..headRef`).
func (g GitAdapter) CommitsAhead(ctx context.Context, repoOrWorktreePath, baseRef, headRef string) (int, error) {
	canon, err := CanonicalizeExistingPath(ctx, repoOrWorktreePath)
	if err != nil {
		return 0, err
	}
	out, stderr, err := g.runGit(ctx, canon, "rev-list", "--count", fmt.Sprintf("%s..%s", baseRef, headRef), "--")
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count %s..%s: %s: %w", baseRef, headRef, strings.TrimSpace(stderr), err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("parse commit count %q: %w", strings.TrimSpace(out), err)
	}
	return n, nil
}

// MergeBranch merges childBranch into the checked-out integration worktree,
// preferring a clean fast-forward merge and falling back to `--no-ff --no-verify`
// when branches have diverged. If merge conflicts occur, it captures all
// conflicted paths and immediately runs `git merge --abort` so BOTH the
// integration worktree and the child worktree remain completely intact.
func (g GitAdapter) MergeBranch(ctx context.Context, integrationPath, childBranch, commitMessage string) (threads.GitMergeResult, error) {
	canon, err := CanonicalizeExistingPath(ctx, integrationPath)
	if err != nil {
		return threads.GitMergeResult{}, err
	}
	msg := strings.TrimSpace(commitMessage)
	if msg == "" {
		msg = fmt.Sprintf("Merge child branch %s into integration branch", childBranch)
	}

	// Prefer a clean fast-forward merge when the integration branch has not
	// diverged (preserves linear conventional commits and avoids unnecessary
	// merge commits). Otherwise perform an internal --no-ff --no-verify merge so
	// repo commit-msg hooks (e.g. Husky/commitlint reading COMMIT_EDITMSG) never
	// fail on linked worktree MERGE_MSG files.
	stdout, stderr, mergeErr := g.runGit(ctx, canon, "merge", "--ff-only", childBranch)
	if mergeErr != nil {
		stdout, stderr, mergeErr = g.runGit(ctx, canon, "merge", "--no-ff", "--no-verify", "-m", msg, childBranch)
	}
	if mergeErr == nil {
		headOut, _, headErr := g.runGit(ctx, canon, "rev-parse", "HEAD")
		if headErr != nil {
			return threads.GitMergeResult{}, fmt.Errorf("read post-merge HEAD: %w", headErr)
		}
		return threads.GitMergeResult{
			Merged:     true,
			NewHeadSHA: strings.TrimSpace(headOut),
			Message:    strings.TrimSpace(stdout),
		}, nil
	}

	// Check whether the failure is a genuine merge conflict (unmerged files or
	// explicit CONFLICT markers), rather than a non-conflict error that happened
	// to leave MERGE_HEAD behind.
	conflictOut, _, _ := g.runGit(ctx, canon, "diff", "--name-only", "--diff-filter=U")
	var conflictFiles []string
	for _, line := range strings.Split(conflictOut, "\n") {
		if f := strings.TrimSpace(line); f != "" {
			conflictFiles = append(conflictFiles, f)
		}
	}
	_, _, mergeHeadErr := g.runGit(ctx, canon, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	isConflict := len(conflictFiles) > 0 ||
		strings.Contains(stdout, "CONFLICT") || strings.Contains(stderr, "CONFLICT")

	if isConflict {
		// Always abort so integration stays clean & untouched while child stays intact.
		if _, abortStderr, abortErr := g.runGit(context.WithoutCancel(ctx), canon, "merge", "--abort"); abortErr != nil {
			return threads.GitMergeResult{}, fmt.Errorf("merge conflict occurred and git merge --abort failed (%s): %w", strings.TrimSpace(abortStderr), abortErr)
		}
		summary := strings.TrimSpace(stderr)
		if summary == "" {
			summary = strings.TrimSpace(stdout)
		}
		if summary == "" {
			summary = "merge conflict between child branch and integration branch"
		}
		return threads.GitMergeResult{
			Merged:        false,
			Conflict:      true,
			ConflictFiles: conflictFiles,
			Message:       summary,
		}, nil
	}

	if mergeHeadErr == nil {
		_, _, _ = g.runGit(context.WithoutCancel(ctx), canon, "merge", "--abort")
	}

	return threads.GitMergeResult{}, fmt.Errorf("git merge %s: %s: %w", childBranch, strings.TrimSpace(stderr), mergeErr)
}

// RemoveWorktree removes a Git worktree cleanly (or with --force when
// explicitly confirmed by human policy).
func (g GitAdapter) RemoveWorktree(ctx context.Context, repoPath, worktreePath string, force bool) error {
	canonRepo, err := CanonicalizeExistingPath(ctx, repoPath)
	if err != nil {
		return err
	}
	// If the directory is already gone on disk, prune stale worktree metadata.
	if _, statErr := os.Stat(worktreePath); errors.Is(statErr, os.ErrNotExist) {
		return g.PruneWorktrees(ctx, canonRepo)
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, worktreePath)
	if _, stderr, err := g.runGit(ctx, canonRepo, args...); err != nil {
		return fmt.Errorf("git worktree remove %s: %s: %w", worktreePath, strings.TrimSpace(stderr), err)
	}
	return nil
}

// DeleteBranch removes a local branch (`-d` when safe, `-D` when forced).
func (g GitAdapter) DeleteBranch(ctx context.Context, repoPath, branchName string, force bool) error {
	canonRepo, err := CanonicalizeExistingPath(ctx, repoPath)
	if err != nil {
		return err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	if _, stderr, err := g.runGit(ctx, canonRepo, "branch", flag, branchName); err != nil {
		// Ignore branch already missing.
		if strings.Contains(stderr, "not found") {
			return nil
		}
		return fmt.Errorf("git branch %s %s: %s: %w", flag, branchName, strings.TrimSpace(stderr), err)
	}
	return nil
}

// PruneWorktrees cleans up stale `.git/worktrees` entries whose directories
// were deleted manually on disk.
func (g GitAdapter) PruneWorktrees(ctx context.Context, repoPath string) error {
	canonRepo, err := CanonicalizeExistingPath(ctx, repoPath)
	if err != nil {
		return err
	}
	if _, stderr, err := g.runGit(ctx, canonRepo, "worktree", "prune"); err != nil {
		return fmt.Errorf("git worktree prune: %s: %w", strings.TrimSpace(stderr), err)
	}
	return nil
}

func (g GitAdapter) runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, g.timeout())
		defer cancel()
	}
	cmd := exec.CommandContext(runCtx, g.gitBin(), append(LongPaths(), args...)...)
	cmd.Dir = dir
	cmd.Env = cleanGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// LongPaths are the options with which git accepts paths over 260 characters.
// Windows needs it: a worktree is several folders deeper than its project.
func LongPaths() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	return []string{"-c", "core.longpaths=true"}
}

func cleanGitEnv() []string {
	var out []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
			continue
		default:
			out = append(out, entry)
		}
	}
	out = append(out, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	return out
}

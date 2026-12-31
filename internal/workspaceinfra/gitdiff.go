package workspaceinfra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/workspace"
	"github.com/MartinAndreev/conduit/internal/workspace/rules"
	"github.com/MartinAndreev/conduit/internal/worktreeinfra"
)

const defaultGitDiffTimeout = 15 * time.Second

var hunkHeaderRE = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// GitDiffAdapter reads live Git working-tree changes and structured file diffs.
type GitDiffAdapter struct {
	GitBinary    string
	Timeout      time.Duration
	MaxDiffBytes int64
}

var (
	_ workspace.GitDiffPort  = GitDiffAdapter{}
	_ workspace.GitWritePort = GitDiffAdapter{}
)

func (g GitDiffAdapter) gitBin() string {
	if strings.TrimSpace(g.GitBinary) != "" {
		return g.GitBinary
	}
	return "git"
}

func (g GitDiffAdapter) timeout() time.Duration {
	if g.Timeout > 0 {
		return g.Timeout
	}
	return defaultGitDiffTimeout
}

func (g GitDiffAdapter) maxDiffBytes() int64 {
	if g.MaxDiffBytes > 0 {
		return g.MaxDiffBytes
	}
	return workspace.DefaultMaxDiffBytes
}

// ListChanges inspects git status + numstat for a worktree root.
func (g GitDiffAdapter) ListChanges(ctx context.Context, rootDir string) (workspace.ChangesSummary, error) {
	if err := ctx.Err(); err != nil {
		return workspace.ChangesSummary{}, err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.ChangesSummary{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	summary := workspace.ChangesSummary{
		RootPath: canonRoot,
		Changes:  []workspace.ChangeEntry{},
	}

	insideOut, _, err := g.runGit(ctx, canonRoot, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(insideOut) != "true" {
		return summary, nil
	}
	summary.IsGitRepo = true

	if symOut, _, symErr := g.runGit(ctx, canonRoot, "symbolic-ref", "--short", "HEAD"); symErr == nil {
		summary.Branch = strings.TrimSpace(symOut)
	}
	if headOut, _, headErr := g.runGit(ctx, canonRoot, "rev-parse", "HEAD"); headErr == nil {
		summary.HeadCommitSHA = strings.TrimSpace(headOut)
	}

	statusOut, _, err := g.runGit(ctx, canonRoot, "status", "--porcelain=v1", "-uall")
	if err != nil {
		return summary, fmt.Errorf("git status: %w", err)
	}

	// Collect numstat from both staged and unstaged diffs.
	type statPair struct {
		add    int
		del    int
		binary bool
	}
	stats := make(map[string]statPair)
	for _, args := range [][]string{
		{"diff", "--numstat"},
		{"diff", "--cached", "--numstat"},
	} {
		out, _, derr := g.runGit(ctx, canonRoot, args...)
		if derr != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimRight(line, "\r")
			if line == "" {
				continue
			}
			parts := strings.Split(line, "\t")
			if len(parts) < 3 {
				continue
			}
			p := parts[2]
			cur := stats[p]
			if parts[0] == "-" || parts[1] == "-" {
				cur.binary = true
			} else {
				a, _ := strconv.Atoi(parts[0])
				d, _ := strconv.Atoi(parts[1])
				cur.add += a
				cur.del += d
			}
			stats[p] = cur
		}
	}

	for _, rawLine := range strings.Split(statusOut, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if len(line) < 4 {
			continue
		}
		x := line[0]
		y := line[1]
		rest := line[3:]
		origPath := ""
		filePath := rest
		if strings.Contains(rest, " -> ") {
			parts := strings.SplitN(rest, " -> ", 2)
			origPath = unquoteGitPath(parts[0])
			filePath = unquoteGitPath(parts[1])
		} else {
			filePath = unquoteGitPath(rest)
		}

		entry := workspace.ChangeEntry{
			Path:         filePath,
			OriginalPath: origPath,
			Status:       classifyStatus(x, y),
			Staged:       x != ' ' && x != '?',
			Unstaged:     y != ' ',
		}
		if st, ok := stats[filePath]; ok {
			entry.Additions = st.add
			entry.Deletions = st.del
			entry.Binary = st.binary
		} else if entry.Status == workspace.StatusUntracked {
			addCount, isBin := countFileLines(filepath.Join(canonRoot, filepath.FromSlash(filePath)))
			entry.Additions = addCount
			entry.Binary = isBin
		}
		summary.TotalAdditions += entry.Additions
		summary.TotalDeletions += entry.Deletions
		summary.Changes = append(summary.Changes, entry)
	}

	sort.Slice(summary.Changes, func(i, j int) bool {
		return summary.Changes[i].Path < summary.Changes[j].Path
	})
	return summary, nil
}

// ReadFileDiff computes the live unified diff and parsed hunks for one file.
func (g GitDiffAdapter) ReadFileDiff(ctx context.Context, rootDir, relPath string) (workspace.FileDiff, error) {
	if err := ctx.Err(); err != nil {
		return workspace.FileDiff{}, err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return workspace.FileDiff{}, fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	decision := rules.DecidePathContainment(rules.PathContainmentFacts{
		CanonicalRoot:     canonRoot,
		RequestedRelative: relPath,
	})
	if decision.Kind != rules.PathAllowed || decision.Normalized == "" {
		return workspace.FileDiff{}, fmt.Errorf("%w: %s", workspace.ErrPathDenied, decision.Reason)
	}

	normPath := decision.Normalized
	status := workspace.StatusModified
	if stOut, _, serr := g.runGit(ctx, canonRoot, "status", "--porcelain=v1", "--", normPath); serr == nil {
		for _, rawLine := range strings.Split(stOut, "\n") {
			if len(rawLine) >= 4 {
				status = classifyStatus(rawLine[0], rawLine[1])
				break
			}
		}
	}

	var unified string
	if status == workspace.StatusUntracked {
		// Build a synthetic added-file unified diff using the bounded file reader.
		content, ferr := (FSAdapter{MaxPreviewBytes: g.maxDiffBytes()}).ReadFile(ctx, canonRoot, normPath)
		if ferr != nil {
			return workspace.FileDiff{}, ferr
		}
		if content.Preview == rules.PreviewBinary {
			return workspace.FileDiff{
				Path:     normPath,
				Status:   status,
				Language: content.Language,
				Binary:   true,
				Unified:  fmt.Sprintf("Binary file %s (untracked)", normPath),
				Hunks:    []workspace.DiffHunk{},
			}, nil
		}
		unified = buildUntrackedDiff(normPath, content.Content)
	} else {
		// Diff against HEAD when HEAD exists, falling back to working-tree diff.
		out, _, derr := g.runGit(ctx, canonRoot, "diff", "--no-color", "-U3", "HEAD", "--", normPath)
		if derr != nil || strings.TrimSpace(out) == "" {
			alt, _, _ := g.runGit(ctx, canonRoot, "diff", "--no-color", "-U3", "--", normPath)
			if strings.TrimSpace(alt) != "" {
				out = alt
			} else {
				cached, _, _ := g.runGit(ctx, canonRoot, "diff", "--no-color", "--cached", "-U3", "--", normPath)
				out = cached
			}
		}
		unified = out
	}

	truncated := false
	maxBytes := int(g.maxDiffBytes())
	if len(unified) > maxBytes {
		unified = unified[:maxBytes]
		truncated = true
	}

	isBinary := strings.Contains(unified, "Binary files ") || strings.Contains(unified, "GIT binary patch")
	hunks, adds, dels := parseUnifiedDiff(unified)

	return workspace.FileDiff{
		Path:      normPath,
		Status:    status,
		Language:  DetectLanguage(normPath),
		Additions: adds,
		Deletions: dels,
		Binary:    isBinary,
		Truncated: truncated,
		Unified:   unified,
		Hunks:     hunks,
	}, nil
}

func buildUntrackedDiff(relPath, content string) string {
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	if content == "" {
		lines = nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", relPath, relPath)
	b.WriteString("new file mode 100644\n")
	b.WriteString("--- /dev/null\n")
	fmt.Fprintf(&b, "+++ b/%s\n", relPath)
	if len(lines) > 0 {
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
		for _, l := range lines {
			b.WriteByte('+')
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func parseUnifiedDiff(raw string) ([]workspace.DiffHunk, int, int) {
	if strings.TrimSpace(raw) == "" {
		return []workspace.DiffHunk{}, 0, 0
	}
	var hunks []workspace.DiffHunk
	var current *workspace.DiffHunk
	oldLine, newLine := 0, 0
	adds, dels := 0, 0

	for _, line := range strings.Split(raw, "\n") {
		if m := hunkHeaderRE.FindStringSubmatch(line); m != nil {
			oldStart, _ := strconv.Atoi(m[1])
			oldCount := 1
			if m[2] != "" {
				oldCount, _ = strconv.Atoi(m[2])
			}
			newStart, _ := strconv.Atoi(m[3])
			newCount := 1
			if m[4] != "" {
				newCount, _ = strconv.Atoi(m[4])
			}
			hunks = append(hunks, workspace.DiffHunk{
				Header:   line,
				OldStart: oldStart,
				OldCount: oldCount,
				NewStart: newStart,
				NewCount: newCount,
				Lines:    []workspace.DiffLine{},
			})
			current = &hunks[len(hunks)-1]
			oldLine = oldStart
			newLine = newStart
			continue
		}
		if current == nil {
			continue
		}
		if line == "" {
			continue
		}
		switch line[0] {
		case '+':
			adds++
			current.Lines = append(current.Lines, workspace.DiffLine{
				Kind:    workspace.DiffAdd,
				NewLine: newLine,
				Content: line[1:],
			})
			newLine++
		case '-':
			dels++
			current.Lines = append(current.Lines, workspace.DiffLine{
				Kind:    workspace.DiffDelete,
				OldLine: oldLine,
				Content: line[1:],
			})
			oldLine++
		case ' ':
			current.Lines = append(current.Lines, workspace.DiffLine{
				Kind:    workspace.DiffContext,
				OldLine: oldLine,
				NewLine: newLine,
				Content: line[1:],
			})
			oldLine++
			newLine++
		case '\\':
			current.Lines = append(current.Lines, workspace.DiffLine{
				Kind:    workspace.DiffMeta,
				Content: line,
			})
		}
	}
	if hunks == nil {
		return []workspace.DiffHunk{}, adds, dels
	}
	return hunks, adds, dels
}

func classifyStatus(x, y byte) workspace.ChangeStatus {
	if x == '?' && y == '?' {
		return workspace.StatusUntracked
	}
	if x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D') {
		return workspace.StatusConflict
	}
	if x == 'R' || y == 'R' {
		return workspace.StatusRenamed
	}
	if x == 'A' || y == 'A' {
		return workspace.StatusAdded
	}
	if x == 'D' || y == 'D' {
		return workspace.StatusDeleted
	}
	return workspace.StatusModified
}

func unquoteGitPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if u, err := strconv.Unquote(p); err == nil {
			return u
		}
	}
	return p
}

func countFileLines(absPath string) (int, bool) {
	info, err := os.Stat(absPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > workspace.DefaultMaxPreviewBytes {
		return 0, false
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return 0, false
	}
	d := rules.DecideFilePreview(rules.FilePreviewFacts{
		IsRegular: true,
		SizeBytes: int64(len(data)),
		Sample:    data,
	})
	if d.Kind == rules.PreviewBinary {
		return 0, true
	}
	if len(data) == 0 {
		return 0, false
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		lines++
	}
	return lines, false
}

func (g GitDiffAdapter) runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, g.timeout())
		defer cancel()
	}
	cmd := exec.CommandContext(runCtx, g.gitBin(), append(worktreeinfra.LongPaths(), args...)...)
	cmd.Dir = dir
	cmd.Env = cleanGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && errors.Is(err, exec.ErrNotFound) {
		return "", "", fmt.Errorf("git binary not found: %w", err)
	}
	return stdout.String(), stderr.String(), err
}

func (g GitDiffAdapter) ensureGitRepo(ctx context.Context, rootDir string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	canonRoot, err := worktreeinfra.CanonicalizeExistingPath(ctx, rootDir)
	if err != nil {
		return "", fmt.Errorf("%w: %w", workspace.ErrNotFound, err)
	}
	insideOut, _, err := g.runGit(ctx, canonRoot, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(insideOut) != "true" {
		return "", workspace.ErrNotGitRepo
	}
	return canonRoot, nil
}

func (g GitDiffAdapter) validateContainedPaths(canonRoot string, paths []string) ([]string, error) {
	clean := make([]string, 0, len(paths))
	for _, raw := range paths {
		dec := rules.DecidePathContainment(rules.PathContainmentFacts{
			CanonicalRoot:     canonRoot,
			RequestedRelative: raw,
		})
		if dec.Kind != rules.PathAllowed || dec.Normalized == "" {
			return nil, fmt.Errorf("%w: %s", workspace.ErrPathDenied, dec.Reason)
		}
		clean = append(clean, dec.Normalized)
	}
	return clean, nil
}

// Stage adds selected paths (or all changes when all=true) to the Git index.
func (g GitDiffAdapter) Stage(ctx context.Context, rootDir string, paths []string, all bool) error {
	canonRoot, err := g.ensureGitRepo(ctx, rootDir)
	if err != nil {
		return err
	}
	var args []string
	if all {
		args = []string{"add", "-A"}
	} else {
		clean, verr := g.validateContainedPaths(canonRoot, paths)
		if verr != nil {
			return verr
		}
		if len(clean) == 0 {
			return fmt.Errorf("%w: paths or all=true required", workspace.ErrInvalidRequest)
		}
		args = append([]string{"add", "--"}, clean...)
	}
	_, stderr, err := g.runGit(ctx, canonRoot, args...)
	if err != nil {
		return fmt.Errorf("git add: %s", strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
	}
	return nil
}

// Unstage removes selected paths (or all staged changes when all=true) from the Git index.
func (g GitDiffAdapter) Unstage(ctx context.Context, rootDir string, paths []string, all bool) error {
	canonRoot, err := g.ensureGitRepo(ctx, rootDir)
	if err != nil {
		return err
	}
	hasHead := true
	if _, _, herr := g.runGit(ctx, canonRoot, "rev-parse", "--verify", "HEAD"); herr != nil {
		hasHead = false
	}
	var args []string
	if all {
		if hasHead {
			args = []string{"reset", "HEAD"}
		} else {
			args = []string{"rm", "-r", "--cached", "--quiet", "."}
		}
	} else {
		clean, verr := g.validateContainedPaths(canonRoot, paths)
		if verr != nil {
			return verr
		}
		if len(clean) == 0 {
			return fmt.Errorf("%w: paths or all=true required", workspace.ErrInvalidRequest)
		}
		if hasHead {
			args = append([]string{"reset", "HEAD", "--"}, clean...)
		} else {
			args = append([]string{"rm", "--cached", "--quiet", "--"}, clean...)
		}
	}
	_, stderr, err := g.runGit(ctx, canonRoot, args...)
	if err != nil {
		return fmt.Errorf("git unstage: %s", strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
	}
	return nil
}

// Commit creates a Git commit with the given message from currently staged changes.
func (g GitDiffAdapter) Commit(ctx context.Context, rootDir, message string) (workspace.GitCommitResult, error) {
	canonRoot, err := g.ensureGitRepo(ctx, rootDir)
	if err != nil {
		return workspace.GitCommitResult{}, err
	}
	msg := strings.TrimSpace(message)
	if msg == "" {
		return workspace.GitCommitResult{}, fmt.Errorf("%w: commit message is required", workspace.ErrInvalidRequest)
	}
	stdout, stderr, err := g.runGit(ctx, canonRoot, "commit", "-m", msg)
	if err != nil {
		return workspace.GitCommitResult{}, fmt.Errorf("git commit: %s", strings.TrimSpace(firstNonEmptyStr(stderr, stdout, err.Error())))
	}
	shaOut, _, _ := g.runGit(ctx, canonRoot, "rev-parse", "HEAD")
	branchOut, _, _ := g.runGit(ctx, canonRoot, "symbolic-ref", "--short", "HEAD")
	summary := strings.TrimSpace(stdout)
	if idx := strings.IndexByte(summary, '\n'); idx >= 0 {
		summary = strings.TrimSpace(summary[:idx])
	}
	return workspace.GitCommitResult{
		CommitSHA: strings.TrimSpace(shaOut),
		Branch:    strings.TrimSpace(branchOut),
		Summary:   summary,
	}, nil
}

// Push pushes the current branch to the configured remote (defaulting to origin).
func (g GitDiffAdapter) Push(ctx context.Context, rootDir, remote string, setUpstream bool) (workspace.GitPushResult, error) {
	canonRoot, err := g.ensureGitRepo(ctx, rootDir)
	if err != nil {
		return workspace.GitPushResult{}, err
	}
	branchOut, _, berr := g.runGit(ctx, canonRoot, "symbolic-ref", "--short", "HEAD")
	if berr != nil || strings.TrimSpace(branchOut) == "" {
		return workspace.GitPushResult{}, fmt.Errorf("%w: detached HEAD cannot be pushed without a branch", workspace.ErrInvalidRequest)
	}
	branch := strings.TrimSpace(branchOut)
	rem := strings.TrimSpace(remote)
	if rem == "" {
		rem = "origin"
	}
	if strings.HasPrefix(rem, "-") || strings.ContainsAny(rem, " \t\r\n") {
		return workspace.GitPushResult{}, fmt.Errorf("%w: invalid git remote name", workspace.ErrInvalidRequest)
	}
	args := []string{"push"}
	if setUpstream {
		args = append(args, "-u")
	}
	args = append(args, rem, branch)
	pushCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	stdout, stderr, err := g.runGit(pushCtx, canonRoot, args...)
	if err != nil {
		return workspace.GitPushResult{}, fmt.Errorf("git push: %s", strings.TrimSpace(firstNonEmptyStr(stderr, stdout, err.Error())))
	}
	return workspace.GitPushResult{
		Remote: rem,
		Branch: branch,
		Output: strings.TrimSpace(firstNonEmptyStr(stderr, stdout)),
	}, nil
}

// Discard brings paths back to HEAD and deletes those that HEAD does not have.
// With all, staged changes stay: only what is not staged is reverted, and
// untracked files are deleted.
func (g GitDiffAdapter) Discard(ctx context.Context, rootDir string, paths []string, all bool) error {
	canonRoot, err := g.ensureGitRepo(ctx, rootDir)
	if err != nil {
		return err
	}
	if all {
		if _, stderr, err := g.runGit(ctx, canonRoot, "checkout", "--", "."); err != nil {
			return fmt.Errorf("git discard tracked: %s", strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
		}
		if _, stderr, err := g.runGit(ctx, canonRoot, "clean", "-fd"); err != nil {
			return fmt.Errorf("git clean untracked: %s", strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
		}
		return nil
	}
	cleanPaths, err := g.validateContainedPaths(canonRoot, paths)
	if err != nil {
		return err
	}
	if len(cleanPaths) == 0 {
		return fmt.Errorf("%w: at least one path is required", workspace.ErrInvalidRequest)
	}
	for _, rel := range cleanPaths {
		if err := g.discardPath(ctx, canonRoot, rel); err != nil {
			return err
		}
	}
	return nil
}

func (g GitDiffAdapter) discardPath(ctx context.Context, canonRoot, rel string) error {
	// A file is deleted only when HEAD does not have it, never because git has
	// failed, for example while an agent runs another git command.
	if _, _, err := g.runGit(ctx, canonRoot, "rev-parse", "--quiet", "--verify", "HEAD:./"+rel); err == nil {
		if _, stderr, err := g.runGit(ctx, canonRoot, "--literal-pathspecs", "checkout", "HEAD", "--", rel); err != nil {
			return fmt.Errorf("git discard %s: %s", rel, strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
		}
		return nil
	}
	target := filepath.Join(canonRoot, filepath.FromSlash(rel))
	if err := checkResolvedParent(canonRoot, target); err != nil {
		return err
	}
	if _, stderr, err := g.runGit(ctx, canonRoot, "--literal-pathspecs", "rm", "-r", "--cached", "--force", "--quiet", "--ignore-unmatch", "--", rel); err != nil {
		return fmt.Errorf("git discard %s: %s", rel, strings.TrimSpace(firstNonEmptyStr(stderr, err.Error())))
	}
	if err := os.RemoveAll(target); err != nil {
		return fmt.Errorf("remove untracked %s: %w", rel, err)
	}
	return nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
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

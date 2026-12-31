// Package githostinfra implements official GitHub and GitLab GitHostProvider
// adapters over REST APIs with credential-provider secret resolution, log
// redaction, remote URL detection, and strict human-only merge enforcement.
package githostinfra

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// RemoteInfo describes a detected Git hosting remote for a local repository.
// RemoteURL is always credential-free (userinfo, query, and fragment stripped).
type RemoteInfo struct {
	PluginID     string `json:"plugin_id"`     // conduit.github | conduit.gitlab
	ProviderName string `json:"provider_name"` // github | gitlab
	Host         string `json:"host"`          // github.com | gitlab.com
	Repo         string `json:"repo"`          // owner/repo or group/subgroup/repo
	RemoteURL    string `json:"-"`
	APIBaseURL   string `json:"-"`
}

// ParseRemoteURL parses SSH or HTTPS Git remote URLs for public GitHub
// (github.com) and GitLab (gitlab.com). Self-hosted enterprise hosts are
// rejected unless explicitly supported so requests can never silently execute
// against the public SaaS API with the wrong host or token.
func ParseRemoteURL(rawURL string) (RemoteInfo, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return RemoteInfo{}, false
	}

	var host, path string
	if strings.HasPrefix(trimmed, "git@") {
		rest := strings.TrimPrefix(trimmed, "git@")
		colonIdx := strings.IndexByte(rest, ':')
		if colonIdx <= 0 {
			return RemoteInfo{}, false
		}
		host = strings.ToLower(strings.TrimSpace(rest[:colonIdx]))
		path = strings.TrimSpace(rest[colonIdx+1:])
	} else if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return RemoteInfo{}, false
		}
		// Reject non-default ports on public SaaS hostnames.
		if u.Port() != "" {
			return RemoteInfo{}, false
		}
		host = strings.ToLower(u.Hostname())
		path = strings.TrimPrefix(u.Path, "/")
	} else {
		return RemoteInfo{}, false
	}

	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" || !strings.Contains(path, "/") {
		return RemoteInfo{}, false
	}

	safeURL := sanitizeRemoteURL(trimmed)
	switch host {
	case "github.com":
		return RemoteInfo{
			PluginID:     "conduit.github",
			ProviderName: "github",
			Host:         host,
			Repo:         path,
			RemoteURL:    safeURL,
			APIBaseURL:   defaultGitHubAPIBase,
		}, true
	case "gitlab.com":
		return RemoteInfo{
			PluginID:     "conduit.gitlab",
			ProviderName: "gitlab",
			Host:         host,
			Repo:         path,
			RemoteURL:    safeURL,
			APIBaseURL:   defaultGitLabAPIBase,
		}, true
	default:
		return RemoteInfo{}, false
	}
}

// GitRemoteDetector inspects a local git worktree/repo for its origin remote,
// current branch, and default base branch.
type GitRemoteDetector struct{}

// DetectRemote reads `git remote get-url origin` (or first available remote).
func (GitRemoteDetector) DetectRemote(ctx context.Context, repoRoot string) (RemoteInfo, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return RemoteInfo{}, fmt.Errorf("empty repo root")
	}
	remoteName, raw, err := resolveGitRemote(ctx, repoRoot)
	if err != nil {
		return RemoteInfo{}, err
	}
	info, ok := ParseRemoteURL(raw)
	if !ok {
		return RemoteInfo{}, fmt.Errorf("unsupported git hosting remote %q (%s) (supported hosts: github.com, gitlab.com)", sanitizeRemoteURL(raw), remoteName)
	}
	return info, nil
}

// PushBranch ensures a local branch is pushed to the detected Git remote
// (preferring origin) before creating a pull/merge request. If the branch does
// not exist locally (e.g. a remote-only head ref), it returns nil so the
// hosting provider can validate it directly.
func (GitRemoteDetector) PushBranch(ctx context.Context, repoRoot, branch string) error {
	repoRoot = strings.TrimSpace(repoRoot)
	branch = strings.TrimSpace(branch)
	if repoRoot == "" || branch == "" {
		return fmt.Errorf("repo root and branch are required to push")
	}
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	localRef := "refs/heads/" + branch
	if _, err := runGit(ctx, repoRoot, "show-ref", "--verify", "--quiet", localRef); err != nil {
		// Branch is not a local ref (may already exist only on the remote).
		return nil
	}
	remoteName, _, err := resolveGitRemote(ctx, repoRoot)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "push", "-u", remoteName, localRef+":"+localRef)
	cmd.Dir = repoRoot
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("git push %s %s failed: %s", remoteName, branch, msg)
	}
	return nil
}

func resolveGitRemote(ctx context.Context, repoRoot string) (name string, rawURL string, err error) {
	if raw, rerr := runGit(ctx, repoRoot, "remote", "get-url", "origin"); rerr == nil && strings.TrimSpace(raw) != "" {
		return "origin", strings.TrimSpace(raw), nil
	}
	remotesRaw, rerr := runGit(ctx, repoRoot, "remote")
	if rerr != nil {
		return "", "", fmt.Errorf("inspect git remotes: %w", rerr)
	}
	lines := strings.Fields(remotesRaw)
	if len(lines) == 0 {
		return "", "", fmt.Errorf("no git remotes configured")
	}
	raw, err := runGit(ctx, repoRoot, "remote", "get-url", lines[0])
	if err != nil {
		return "", "", fmt.Errorf("read git remote %q: %w", lines[0], err)
	}
	return lines[0], strings.TrimSpace(raw), nil
}

// CurrentBranch returns the active branch name in repoRoot.
func (GitRemoteDetector) CurrentBranch(ctx context.Context, repoRoot string) (string, error) {
	out, err := runGit(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(out)
	if branch == "" || branch == "HEAD" {
		return "", nil
	}
	return branch, nil
}

// DefaultBaseBranch returns the repository's default remote branch (e.g. main).
func (GitRemoteDetector) DefaultBaseBranch(ctx context.Context, repoRoot string) string {
	out, err := runGit(ctx, repoRoot, "symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	if err == nil {
		trimmed := strings.TrimSpace(out)
		trimmed = strings.TrimPrefix(trimmed, "origin/")
		if trimmed != "" {
			return trimmed
		}
	}
	return "main"
}

// PRDiffSummary captures bounded Git context (commits, stat, diff, and working
// tree status) between baseBranch and headBranch for AI PR draft generation.
type PRDiffSummary struct {
	BaseRef    string
	HeadRef    string
	Commits    string
	DiffStat   string
	DiffPatch  string
	StatusHint string
}

// PRDiffContext inspects local Git history and diff between baseBranch and
// headBranch in repoRoot, bounding output sizes for fast LLM summarization.
func (GitRemoteDetector) PRDiffContext(ctx context.Context, repoRoot, baseBranch, headBranch string) (PRDiffSummary, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	baseBranch = strings.TrimSpace(baseBranch)
	headBranch = strings.TrimSpace(headBranch)
	if repoRoot == "" {
		return PRDiffSummary{}, fmt.Errorf("repo root is required")
	}
	if strings.HasPrefix(baseBranch, "-") || strings.HasPrefix(headBranch, "-") {
		return PRDiffSummary{}, fmt.Errorf("invalid branch name")
	}

	baseRef := baseBranch
	if baseRef != "" {
		if _, err := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+baseRef); err == nil {
			baseRef = "origin/" + baseRef
		} else if _, err := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+baseRef); err != nil {
			baseRef = ""
		}
	}
	headRef := headBranch
	if headRef != "" {
		if _, err := runGit(ctx, repoRoot, "rev-parse", "--verify", "--quiet", "refs/heads/"+headRef); err != nil {
			headRef = "HEAD"
		}
	} else {
		headRef = "HEAD"
	}

	var commits, stat, patch string
	if baseRef != "" {
		commits, _ = runGit(ctx, repoRoot, "log", "--no-merges", "-n", "30", "--pretty=format:%h %s%n%b", baseRef+".."+headRef, "--")
		stat, _ = runGit(ctx, repoRoot, "diff", "--stat", baseRef+"..."+headRef, "--")
		patch, _ = runGit(ctx, repoRoot, "diff", "--unified=2", baseRef+"..."+headRef, "--")
	} else {
		commits, _ = runGit(ctx, repoRoot, "log", "--no-merges", "-n", "10", "--pretty=format:%h %s%n%b", headRef)
		stat, _ = runGit(ctx, repoRoot, "show", "--stat", "--pretty=format:", headRef)
	}
	statusOut, _ := runGit(ctx, repoRoot, "status", "--short")

	return PRDiffSummary{
		BaseRef:    baseRef,
		HeadRef:    headRef,
		Commits:    truncateUTF8(strings.TrimSpace(commits), 4000),
		DiffStat:   truncateUTF8(strings.TrimSpace(stat), 4000),
		DiffPatch:  truncateUTF8(strings.TrimSpace(patch), 12000),
		StatusHint: truncateUTF8(strings.TrimSpace(statusOut), 1000),
	}, nil
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes || maxBytes <= 0 {
		return s
	}
	cut := s[:maxBytes]
	// Avoid splitting a multi-byte UTF-8 rune.
	for len(cut) > 0 && (cut[len(cut)-1]&0xC0) == 0x80 {
		cut = cut[:len(cut)-1]
	}
	return cut + "\n… (truncated)"
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

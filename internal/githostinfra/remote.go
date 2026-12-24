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
type RemoteInfo struct {
	PluginID     string `json:"plugin_id"`     // conduit.github | conduit.gitlab
	ProviderName string `json:"provider_name"` // github | gitlab
	Host         string `json:"host"`          // e.g. github.com, gitlab.com
	Repo         string `json:"repo"`          // owner/repo or group/subgroup/repo
	RemoteURL    string `json:"remote_url"`
	APIBaseURL   string `json:"api_base_url,omitempty"`
}

// ParseRemoteURL parses SSH or HTTPS Git remote URLs for GitHub and GitLab
// (including self-hosted instances whose hostname contains "gitlab" or "github").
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
		host = strings.ToLower(u.Hostname())
		path = strings.TrimPrefix(u.Path, "/")
	} else {
		return RemoteInfo{}, false
	}

	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" || !strings.Contains(path, "/") {
		return RemoteInfo{}, false
	}

	switch {
	case host == "github.com":
		return RemoteInfo{
			PluginID:     "conduit.github",
			ProviderName: "github",
			Host:         host,
			Repo:         path,
			RemoteURL:    trimmed,
			APIBaseURL:   defaultGitHubAPIBase,
		}, true
	case strings.Contains(host, "github"):
		return RemoteInfo{
			PluginID:     "conduit.github",
			ProviderName: "github",
			Host:         host,
			Repo:         path,
			RemoteURL:    trimmed,
			APIBaseURL:   "https://" + host + "/api/v3",
		}, true
	case host == "gitlab.com":
		return RemoteInfo{
			PluginID:     "conduit.gitlab",
			ProviderName: "gitlab",
			Host:         host,
			Repo:         path,
			RemoteURL:    trimmed,
			APIBaseURL:   defaultGitLabAPIBase,
		}, true
	case strings.Contains(host, "gitlab"):
		return RemoteInfo{
			PluginID:     "conduit.gitlab",
			ProviderName: "gitlab",
			Host:         host,
			Repo:         path,
			RemoteURL:    trimmed,
			APIBaseURL:   "https://" + host + "/api/v4",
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
	raw, err := runGit(ctx, repoRoot, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(raw) == "" {
		remotesRaw, rerr := runGit(ctx, repoRoot, "remote")
		if rerr != nil {
			return RemoteInfo{}, fmt.Errorf("inspect git remotes: %w", rerr)
		}
		lines := strings.Fields(remotesRaw)
		if len(lines) == 0 {
			return RemoteInfo{}, fmt.Errorf("no git remotes configured")
		}
		raw, err = runGit(ctx, repoRoot, "remote", "get-url", lines[0])
		if err != nil {
			return RemoteInfo{}, fmt.Errorf("read git remote %q: %w", lines[0], err)
		}
	}
	info, ok := ParseRemoteURL(raw)
	if !ok {
		return RemoteInfo{}, fmt.Errorf("unsupported git hosting remote %q (expected GitHub or GitLab)", strings.TrimSpace(raw))
	}
	return info, nil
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

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

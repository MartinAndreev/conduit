package worktreeinfra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MartinAndreev/conduit/internal/projectinfra"
	"github.com/MartinAndreev/conduit/internal/threads"
)

// CanonicalizeExistingPath resolves symlinks (including macOS /var -> /private/var)
// and real filesystem case spelling for an existing directory.
func CanonicalizeExistingPath(ctx context.Context, rawPath string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("%w: path is empty", threads.ErrInvalidRequest)
	}
	dir, err := (projectinfra.Directories{}).Resolve(ctx, trimmed, "")
	if err != nil {
		return "", err
	}
	return dir.CanonicalPath, nil
}

// CanonicalizeTargetPath resolves the canonical path of a worktree location
// that may not exist on disk yet by canonicalizing its deepest existing
// ancestor directory and re-attaching the remaining clean path segments.
func CanonicalizeTargetPath(ctx context.Context, rawPath string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", fmt.Errorf("%w: invalid target path", threads.ErrInvalidRequest)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve absolute worktree path: %w", err)
	}
	clean := filepath.Clean(abs)

	// Walk upward until we hit an existing directory we can canonicalize.
	var tail []string
	cur := clean
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		info, statErr := os.Stat(cur)
		if statErr == nil && info.IsDir() {
			canonBase, err := CanonicalizeExistingPath(ctx, cur)
			if err != nil {
				return "", err
			}
			parts := make([]string, 0, 1+len(tail))
			parts = append(parts, canonBase)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...), nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

// BuildWorktreePath computes the target directory for a new worktree according
// to the project's layout policy:
//   - Default (conduit_home): <dataDir>/worktrees/<project-slug>-<hash8>/<worktreeSlug>
//   - Optional sibling override: <repoParent>/<repoName>-worktrees/<worktreeSlug>
//     (or <policy.CustomBaseDir>/<worktreeSlug> when CustomBaseDir is set).
func BuildWorktreePath(dataDir, projectID, repoCanonicalRoot, worktreeSlug string, policy threads.ProjectWorktreePolicy) (string, error) {
	wtSlug := threads.NormalizeSlug(worktreeSlug)
	if wtSlug == "" {
		return "", fmt.Errorf("%w: worktree slug is empty", threads.ErrInvalidRequest)
	}

	mode := policy.LayoutMode
	if mode == "" {
		mode = threads.WorktreeLayoutConduitHome
	}
	if !threads.ValidWorktreeLayoutMode(mode) {
		return "", fmt.Errorf("%w: unsupported worktree layout mode %q", threads.ErrInvalidRequest, mode)
	}

	switch mode {
	case threads.WorktreeLayoutSibling:
		if custom := strings.TrimSpace(policy.CustomBaseDir); custom != "" {
			return filepath.Join(custom, wtSlug), nil
		}
		if strings.TrimSpace(repoCanonicalRoot) == "" {
			return "", fmt.Errorf("%w: repo canonical root is required for sibling worktree layout", threads.ErrInvalidRequest)
		}
		repoClean := filepath.Clean(repoCanonicalRoot)
		repoName := threads.NormalizeSlug(filepath.Base(repoClean))
		if repoName == "" {
			repoName = "repo"
		}
		return filepath.Join(filepath.Dir(repoClean), repoName+"-worktrees", wtSlug), nil

	default:
		if strings.TrimSpace(dataDir) == "" {
			return "", fmt.Errorf("%w: data directory is required for conduit_home worktree layout", threads.ErrInvalidRequest)
		}
		projName := threads.NormalizeSlug(filepath.Base(strings.TrimSpace(repoCanonicalRoot)))
		if projName == "" {
			projName = threads.NormalizeSlug(projectID)
		}
		if projName == "" {
			projName = "project"
		}
		sum := sha256.Sum256([]byte(projectID + "\x00" + repoCanonicalRoot))
		shortHash := hex.EncodeToString(sum[:4])
		projDir := fmt.Sprintf("%s-%s", projName, shortHash)
		return filepath.Join(dataDir, "worktrees", projDir, wtSlug), nil
	}
}

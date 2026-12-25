package workspace

import (
	"context"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

// WatchedRoot identifies one project root directory observed for live FS/Git changes.
type WatchedRoot struct {
	ProjectID string
	RootPath  string
}

// ProjectWatcher performs lightweight, bounded mtime/git-index fingerprinting
// across registered projects so external or bot edits automatically trigger
// `workbench.files_changed` WebSocket events without heavy OS descriptor limits.
type ProjectWatcher struct {
	listRoots   func(ctx context.Context) []WatchedRoot
	publishLive func(kind string, payload any)
	interval    time.Duration

	mu       sync.Mutex
	hashes   map[string]uint64
	stopCh   chan struct{}
	doneCh   chan struct{}
	running  bool
}

func NewProjectWatcher(
	listRoots func(ctx context.Context) []WatchedRoot,
	publishLive func(kind string, payload any),
	interval time.Duration,
) *ProjectWatcher {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	return &ProjectWatcher{
		listRoots:   listRoots,
		publishLive: publishLive,
		interval:    interval,
		hashes:      make(map[string]uint64),
	}
}

func (w *ProjectWatcher) Start() {
	var stopCh, doneCh chan struct{}
	start := false
	_ = lockscope.WithMutexLock(&w.mu, func() error {
		if w.running {
			return nil
		}
		w.running = true
		w.stopCh = make(chan struct{})
		w.doneCh = make(chan struct{})
		stopCh = w.stopCh
		doneCh = w.doneCh
		start = true
		return nil
	})
	if !start {
		return
	}
	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()
		// Prime initial baseline without firing spurious startup events.
		w.scanOnce(context.Background(), false)
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				w.scanOnce(context.Background(), true)
			}
		}
	}()
}

func (w *ProjectWatcher) Close() error {
	var stopCh, doneCh chan struct{}
	_ = lockscope.WithMutexLock(&w.mu, func() error {
		if !w.running {
			return nil
		}
		w.running = false
		stopCh = w.stopCh
		doneCh = w.doneCh
		return nil
	})
	if stopCh == nil {
		return nil
	}
	close(stopCh)
	<-doneCh
	return nil
}

func (w *ProjectWatcher) scanOnce(ctx context.Context, emit bool) {
	if w.listRoots == nil {
		return
	}
	roots := w.listRoots(ctx)
	for _, r := range roots {
		if strings.TrimSpace(r.ProjectID) == "" || strings.TrimSpace(r.RootPath) == "" {
			continue
		}
		fp := fingerprintRoot(r.RootPath)
		changed := false
		_ = lockscope.WithMutexLock(&w.mu, func() error {
			prev, seen := w.hashes[r.ProjectID]
			w.hashes[r.ProjectID] = fp
			if seen && prev != fp {
				changed = true
			}
			return nil
		})
		if emit && changed && w.publishLive != nil {
			w.publishLive("workbench.files_changed", map[string]any{
				"project_id": r.ProjectID,
			})
		}
	}
}

// fingerprintRoot hashes bounded directory mtimes (depth <= 2, skipping heavy
// vendor/node_modules/.git/objects trees) plus .git/index and .git/HEAD mtimes.
func fingerprintRoot(root string) uint64 {
	h := fnv.New64a()
	// Always observe key Git state files for instant Changes tab refresh.
	for _, gitFile := range []string{
		filepath.Join(root, ".git", "HEAD"),
		filepath.Join(root, ".git", "index"),
		filepath.Join(root, ".git", "packed-refs"),
	} {
		if st, err := os.Stat(gitFile); err == nil {
			_, _ = fmt.Fprintf(h, "%s:%d:%d;", gitFile, st.Size(), st.ModTime().UnixNano())
		}
	}
	entries := 0
	const maxEntries = 400
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		if rel != "." {
			name := d.Name()
			if d.IsDir() {
				switch name {
				case ".git", "node_modules", "vendor", "dist", "build", ".next", "target", "__pycache__", ".venv", ".worktrees":
					return filepath.SkipDir
				}
				if strings.Count(rel, string(filepath.Separator)) >= 2 {
					return filepath.SkipDir
				}
			}
		}
		entries++
		if entries > maxEntries {
			return filepath.SkipAll
		}
		if info, ierr := d.Info(); ierr == nil {
			_, _ = fmt.Fprintf(h, "%s:%d:%d;", rel, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return h.Sum64()
}

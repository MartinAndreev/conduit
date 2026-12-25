package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
)

func TestListCleanupCandidatesAndBulkCleanupJob(t *testing.T) {
	dir := t.TempDir()
	childDir := filepath.Join(dir, "wt-child")
	parentDir := filepath.Join(dir, "wt-parent")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(childDir, "payload.txt"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

	var (
		mu             sync.Mutex
		deleteOrder    []string
		closedTermIDs  []domainterminal.ID
		evictedDirs    []string
		prunedProjects []string
		events         []string
	)

	svc := NewService(Config{
		Now: func() time.Time { return now },
		ListProjects: func(_ context.Context) []ProjectInfo {
			return []ProjectInfo{{ID: "proj_1", Name: "Conduit", Path: dir}}
		},
		ListThreads: func(_ context.Context, _ string) []ThreadInfo {
			return []ThreadInfo{
				{ID: "thr_arch", Title: "Archived feature", Archived: true},
				{ID: "thr_act", Title: "Active feature", Archived: false},
			}
		},
		ListWorktrees: func(_ context.Context, _, _ string) []WorktreeInfo {
			return []WorktreeInfo{
				{ID: "wt_parent", ThreadID: "thr_arch", Branch: "feat/old", Path: parentDir, Role: "integration", UpdatedAt: now.Add(-15 * 24 * time.Hour)},
				{ID: "wt_child", ThreadID: "thr_arch", Branch: "feat/old-coder", Path: childDir, Role: "child", UpdatedAt: now.Add(-15 * 24 * time.Hour)},
				{ID: "wt_dirty", ThreadID: "thr_act", Branch: "feat/dirty", Path: filepath.Join(dir, "dirty"), Role: "integration", Dirty: true, Missing: false, UpdatedAt: now.Add(-2 * time.Hour)},
			}
		},
		InspectWorktreeDirty: func(_ context.Context, _, p string) bool {
			return filepath.Base(p) == "dirty"
		},
		ListTerminals: func(_ context.Context) []domainterminal.Session {
			return []domainterminal.Session{
				{ID: "term_child", ProjectID: "proj_1", WorktreeID: "wt_child", Cwd: childDir, Status: domainterminal.StatusRunning},
			}
		},
		CloseTerminal: func(_ context.Context, tid domainterminal.ID) error {
			mu.Lock()
			closedTermIDs = append(closedTermIDs, tid)
			mu.Unlock()
			return nil
		},
		EvictWorkspaceDir: func(d string) int {
			mu.Lock()
			evictedDirs = append(evictedDirs, d)
			mu.Unlock()
			return 1
		},
		DeleteWorktree: func(_ context.Context, _, wid string, _, forceDirty bool) error {
			mu.Lock()
			deleteOrder = append(deleteOrder, wid)
			mu.Unlock()
			if wid == "wt_dirty" && !forceDirty {
				return errors.New("worktree has uncommitted changes")
			}
			return nil
		},
		PruneProject: func(_ context.Context, pid string) {
			mu.Lock()
			prunedProjects = append(prunedProjects, pid)
			mu.Unlock()
		},
		PublishLive: func(kind string, _ any) {
			mu.Lock()
			events = append(events, kind)
			mu.Unlock()
		},
	})

	candidates := svc.ListCleanupCandidates(context.Background())
	if len(candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(candidates))
	}
	foundChild := false
	for _, c := range candidates {
		if c.WorktreeID == "wt_child" {
			foundChild = true
			if !c.Recommended || c.SizeBytes != 2048 || c.ActivePTYCount != 1 || c.AgeDays != 15 {
				t.Fatalf("unexpected child candidate metadata: %+v", c)
			}
		}
	}
	if !foundChild {
		t.Fatal("missing wt_child candidate")
	}

	// Pass parent BEFORE child in request; service must delete child first!
	job, err := svc.StartBulkCleanup(context.Background(), StartCleanupRequest{
		Items: []CleanupTarget{
			{ProjectID: "proj_1", WorktreeID: "wt_parent"},
			{ProjectID: "proj_1", WorktreeID: "wt_child"},
			{ProjectID: "proj_1", WorktreeID: "wt_dirty"},
		},
		DeleteBranches: true,
		ForceDirty:     false,
	})
	if err != nil {
		t.Fatalf("StartBulkCleanup failed: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, gerr := svc.GetCleanupJob(job.ID)
		if gerr != nil {
			t.Fatalf("GetCleanupJob: %v", gerr)
		}
		if cur.Status != "running" {
			if cur.Status != "completed_with_errors" || cur.Deleted != 2 || cur.Failed != 1 {
				t.Fatalf("unexpected final job state: %+v", cur)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(deleteOrder) != 3 || deleteOrder[0] != "wt_child" {
				t.Fatalf("expected wt_child deleted first, got order %v", deleteOrder)
			}
			if len(closedTermIDs) != 1 || closedTermIDs[0] != "term_child" {
				t.Fatalf("expected term_child closed before removal, got %v", closedTermIDs)
			}
			if len(prunedProjects) != 1 || prunedProjects[0] != "proj_1" {
				t.Fatalf("expected proj_1 pruned after cleanup, got %v", prunedProjects)
			}
			if len(evictedDirs) < 2 {
				t.Fatalf("expected workspace sessions evicted, got %v", evictedDirs)
			}
			if len(events) < 2 || events[len(events)-1] != "worktree.cleanup_completed" {
				t.Fatalf("expected cleanup_completed WS event, got %v", events)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for bulk cleanup job to complete")
}

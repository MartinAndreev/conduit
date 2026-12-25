package resources

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domainterminal "github.com/MartinAndreev/conduit/internal/terminal"
)

const (
	maxRetainedCleanupJobs = 20
	maxDirSizeScanBudget   = 120 * time.Millisecond
	maxDirSizeScanEntries  = 12_000
	staleAgeDaysThreshold  = 7
)

// ErrCleanupJobNotFound reports an unknown bulk cleanup job identifier.
var ErrCleanupJobNotFound = errors.New("cleanup job not found")

// CleanupCandidateDTO represents one discoverable worktree eligible for bulk cleanup.
type CleanupCandidateDTO struct {
	ProjectID      string    `json:"project_id"`
	ProjectName    string    `json:"project_name"`
	ThreadID       string    `json:"thread_id,omitempty"`
	ThreadTitle    string    `json:"thread_title,omitempty"`
	ThreadArchived bool      `json:"thread_archived"`
	WorktreeID     string    `json:"worktree_id"`
	BranchName     string    `json:"branch_name"`
	CanonicalPath  string    `json:"canonical_path"`
	Role           string    `json:"role"`
	Dirty          bool      `json:"dirty"`
	Missing        bool      `json:"missing"`
	SizeBytes      uint64    `json:"size_bytes"`
	SizeApproximate bool     `json:"size_approximate,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
	AgeDays        int       `json:"age_days"`
	Recommended    bool      `json:"recommended"`
	Reason         string    `json:"reason"`
	ActivePTYCount int       `json:"active_pty_count"`
}

// CleanupTarget identifies one worktree to delete in a bulk cleanup job.
type CleanupTarget struct {
	ProjectID  string `json:"project_id"`
	WorktreeID string `json:"worktree_id"`
}

// StartCleanupRequest kicks off an asynchronous bulk worktree cleanup job.
type StartCleanupRequest struct {
	Items          []CleanupTarget `json:"items"`
	DeleteBranches bool            `json:"delete_branches"`
	ForceDirty     bool            `json:"force_dirty"`
}

// CleanupJobItemDTO tracks per-worktree progress inside a bulk cleanup job.
type CleanupJobItemDTO struct {
	ProjectID     string `json:"project_id"`
	ProjectName   string `json:"project_name,omitempty"`
	WorktreeID    string `json:"worktree_id"`
	BranchName    string `json:"branch_name,omitempty"`
	CanonicalPath string `json:"canonical_path,omitempty"`
	Role          string `json:"role,omitempty"`
	Status        string `json:"status"` // pending | deleting | deleted | failed
	Error         string `json:"error,omitempty"`
}

// CleanupJobDTO tracks an asynchronous bulk worktree cleanup job.
type CleanupJobDTO struct {
	ID             string              `json:"id"`
	Status         string              `json:"status"` // running | completed | completed_with_errors
	Total          int                 `json:"total"`
	Completed      int                 `json:"completed"`
	Deleted        int                 `json:"deleted"`
	Failed         int                 `json:"failed"`
	DeleteBranches bool                `json:"delete_branches"`
	ForceDirty     bool                `json:"force_dirty"`
	StartedAt      time.Time           `json:"started_at"`
	FinishedAt     *time.Time          `json:"finished_at,omitempty"`
	Items          []CleanupJobItemDTO `json:"items"`
}

// ListCleanupCandidates scans all registered projects' worktrees on demand and
// returns enriched candidates (age, bounded disk size, dirty warning, PTY count).
func (s *Service) ListCleanupCandidates(ctx context.Context) []CleanupCandidateDTO {
	now := s.cfg.Now()
	var projects []ProjectInfo
	if s.cfg.ListProjects != nil {
		projects = s.cfg.ListProjects(ctx)
	}
	var terminals []domainterminal.Session
	if s.cfg.ListTerminals != nil {
		terminals = s.cfg.ListTerminals(ctx)
	}

	candidates := make([]CleanupCandidateDTO, 0, 16)
	for _, p := range projects {
		var threads []ThreadInfo
		if s.cfg.ListThreads != nil {
			threads = s.cfg.ListThreads(ctx, p.ID)
		}
		threadByID := make(map[string]ThreadInfo, len(threads))
		for _, th := range threads {
			threadByID[th.ID] = th
		}

		// List all worktrees for project (threadID="" returns every worktree).
		var wts []WorktreeInfo
		if s.cfg.ListWorktrees != nil {
			wts = s.cfg.ListWorktrees(ctx, p.ID, "")
		}
		seen := make(map[string]struct{}, len(wts))
		for _, wt := range wts {
			if _, dup := seen[wt.ID]; dup {
				continue
			}
			seen[wt.ID] = struct{}{}

			th := threadByID[wt.ThreadID]
			dirty := wt.Dirty
			if !wt.Missing && s.cfg.InspectWorktreeDirty != nil && wt.Path != "" {
				dirty = s.cfg.InspectWorktreeDirty(ctx, p.ID, wt.Path)
			}

			var sizeBytes uint64
			var approx bool
			if !wt.Missing && wt.Path != "" {
				sizeBytes, approx = estimateDirSizeBounded(wt.Path, maxDirSizeScanBudget, maxDirSizeScanEntries)
			}

			ageDays := 0
			if !wt.UpdatedAt.IsZero() && now.After(wt.UpdatedAt) {
				ageDays = int(now.Sub(wt.UpdatedAt).Hours() / 24)
			}

			ptyCount := countMatchingTerminals(terminals, wt.ID, wt.Path)

			recommended, reason := classifyCleanupCandidate(wt, th.Archived, ageDays)
			candidates = append(candidates, CleanupCandidateDTO{
				ProjectID:       p.ID,
				ProjectName:     p.Name,
				ThreadID:        wt.ThreadID,
				ThreadTitle:     th.Title,
				ThreadArchived:  th.Archived,
				WorktreeID:      wt.ID,
				BranchName:      wt.Branch,
				CanonicalPath:   wt.Path,
				Role:            wt.Role,
				Dirty:           dirty,
				Missing:         wt.Missing,
				SizeBytes:       sizeBytes,
				SizeApproximate: approx,
				UpdatedAt:       wt.UpdatedAt,
				AgeDays:         ageDays,
				Recommended:     recommended,
				Reason:          reason,
				ActivePTYCount:  ptyCount,
			})
		}
	}

	// Sort: recommended first, then child before integration, then oldest first.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Recommended != candidates[j].Recommended {
			return candidates[i].Recommended
		}
		if candidates[i].AgeDays != candidates[j].AgeDays {
			return candidates[i].AgeDays > candidates[j].AgeDays
		}
		if candidates[i].ProjectName != candidates[j].ProjectName {
			return candidates[i].ProjectName < candidates[j].ProjectName
		}
		return candidates[i].BranchName < candidates[j].BranchName
	})
	return candidates
}

func classifyCleanupCandidate(wt WorktreeInfo, archived bool, ageDays int) (bool, string) {
	switch {
	case wt.Missing:
		return true, "Missing on disk"
	case archived:
		return true, "Archived thread"
	case wt.Role == "child":
		return true, "Child agent worktree"
	case ageDays >= staleAgeDaysThreshold:
		return true, fmt.Sprintf("Inactive %dd", ageDays)
	default:
		if ageDays > 0 {
			return false, fmt.Sprintf("Active (%dd ago)", ageDays)
		}
		return false, "Active worktree"
	}
}

func countMatchingTerminals(terms []domainterminal.Session, worktreeID, canonicalPath string) int {
	n := 0
	for _, ts := range terms {
		if ts.Status != domainterminal.StatusRunning {
			continue
		}
		if terminalMatchesWorktree(ts, worktreeID, canonicalPath) {
			n++
		}
	}
	return n
}

func terminalMatchesWorktree(ts domainterminal.Session, worktreeID, canonicalPath string) bool {
	if worktreeID != "" && ts.WorktreeID == worktreeID {
		return true
	}
	target := strings.TrimRight(strings.TrimSpace(canonicalPath), "/\\")
	if target == "" {
		return false
	}
	cwd := strings.TrimRight(strings.TrimSpace(ts.Cwd), "/\\")
	return cwd == target || strings.HasPrefix(cwd, target+"/") || strings.HasPrefix(cwd, target+"\\")
}

func estimateDirSizeBounded(root string, budget time.Duration, maxEntries int) (uint64, bool) {
	deadline := time.Now().Add(budget)
	var total uint64
	entries := 0
	approx := false

	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		entries++
		if entries > maxEntries || (entries%256 == 0 && time.Now().After(deadline)) {
			approx = true
			return fs.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			sz := info.Size()
			if sz > 0 {
				total += uint64(sz)
			}
		}
		return nil
	})
	return total, approx
}

// StartBulkCleanup creates a background bulk cleanup job, publishes live WS
// progress events, and returns the initial job snapshot immediately.
func (s *Service) StartBulkCleanup(ctx context.Context, req StartCleanupRequest) (CleanupJobDTO, error) {
	if s.cfg.DeleteWorktree == nil {
		return CleanupJobDTO{}, errors.New("worktree cleanup executor is not configured")
	}
	if len(req.Items) == 0 {
		return CleanupJobDTO{}, errors.New("at least one worktree must be selected")
	}

	// Deduplicate targets and enrich metadata before launching background worker.
	projNames := make(map[string]string)
	if s.cfg.ListProjects != nil {
		for _, p := range s.cfg.ListProjects(ctx) {
			projNames[p.ID] = p.Name
		}
	}
	wtLookup := make(map[string]WorktreeInfo)
	if s.cfg.ListWorktrees != nil {
		seenProj := make(map[string]bool)
		for _, t := range req.Items {
			pid := strings.TrimSpace(t.ProjectID)
			if pid == "" || seenProj[pid] {
				continue
			}
			seenProj[pid] = true
			for _, wt := range s.cfg.ListWorktrees(ctx, pid, "") {
				wtLookup[pid+"/"+wt.ID] = wt
			}
		}
	}

	seenKey := make(map[string]bool, len(req.Items))
	items := make([]CleanupJobItemDTO, 0, len(req.Items))
	for _, t := range req.Items {
		pid := strings.TrimSpace(t.ProjectID)
		wid := strings.TrimSpace(t.WorktreeID)
		if pid == "" || wid == "" {
			continue
		}
		key := pid + "/" + wid
		if seenKey[key] {
			continue
		}
		seenKey[key] = true
		wt := wtLookup[key]
		items = append(items, CleanupJobItemDTO{
			ProjectID:     pid,
			ProjectName:   projNames[pid],
			WorktreeID:    wid,
			BranchName:    wt.Branch,
			CanonicalPath: wt.Path,
			Role:          wt.Role,
			Status:        "pending",
		})
	}
	if len(items) == 0 {
		return CleanupJobDTO{}, errors.New("no valid worktree targets provided")
	}

	// Delete child worktrees before parent integration worktrees so parent removal
	// succeeds cleanly when both are selected together.
	sort.SliceStable(items, func(i, j int) bool {
		ci := items[i].Role == "child"
		cj := items[j].Role == "child"
		return ci && !cj
	})

	jobID, err := id.New("clean")
	if err != nil {
		return CleanupJobDTO{}, err
	}
	job := &CleanupJobDTO{
		ID:             jobID,
		Status:         "running",
		Total:          len(items),
		DeleteBranches: req.DeleteBranches,
		ForceDirty:     req.ForceDirty,
		StartedAt:      s.cfg.Now(),
		Items:          items,
	}

	_ = lockscope.WithMutexLock(&s.cleanupMu, func() error {
		s.cleanupJobs[jobID] = job
		s.jobOrder = append(s.jobOrder, jobID)
		for len(s.jobOrder) > maxRetainedCleanupJobs {
			oldest := s.jobOrder[0]
			if existing, ok := s.cleanupJobs[oldest]; ok && existing.Status == "running" {
				break
			}
			delete(s.cleanupJobs, oldest)
			s.jobOrder = s.jobOrder[1:]
		}
		return nil
	})

	snap := cloneCleanupJob(job)
	s.emit("worktree.cleanup_progress", snap)

	go s.runBulkCleanupJob(jobID)
	return snap, nil
}

// GetCleanupJob returns a point-in-time snapshot of one bulk cleanup job.
func (s *Service) GetCleanupJob(jobID string) (CleanupJobDTO, error) {
	var snap CleanupJobDTO
	var found bool
	_ = lockscope.WithMutexLock(&s.cleanupMu, func() error {
		if j, ok := s.cleanupJobs[strings.TrimSpace(jobID)]; ok {
			snap = cloneCleanupJob(j)
			found = true
		}
		return nil
	})
	if !found {
		return CleanupJobDTO{}, ErrCleanupJobNotFound
	}
	return snap, nil
}

// ListCleanupJobs returns active and recent bulk cleanup jobs newest-first.
func (s *Service) ListCleanupJobs() []CleanupJobDTO {
	var out []CleanupJobDTO
	_ = lockscope.WithMutexLock(&s.cleanupMu, func() error {
		out = make([]CleanupJobDTO, 0, len(s.jobOrder))
		for i := len(s.jobOrder) - 1; i >= 0; i-- {
			if j, ok := s.cleanupJobs[s.jobOrder[i]]; ok {
				out = append(out, cloneCleanupJob(j))
			}
		}
		return nil
	})
	return out
}

func (s *Service) runBulkCleanupJob(jobID string) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("bulk cleanup job panicked", "job_id", jobID, "panic", r)
		}
	}()

	jobSnap, err := s.GetCleanupJob(jobID)
	if err != nil {
		return
	}

	touchedProjects := make(map[string]bool)
	for idx, item := range jobSnap.Items {
		s.updateJobItem(jobID, idx, "deleting", "")

		itemCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		// 1) Release any warm agent sessions or live PTYs holding handles in this worktree.
		if s.cfg.EvictWorkspaceDir != nil && item.CanonicalPath != "" {
			_ = s.cfg.EvictWorkspaceDir(item.CanonicalPath)
		}
		if s.cfg.ListTerminals != nil && s.cfg.CloseTerminal != nil {
			for _, ts := range s.cfg.ListTerminals(itemCtx) {
				if ts.Status == domainterminal.StatusRunning && terminalMatchesWorktree(ts, item.WorktreeID, item.CanonicalPath) {
					closeCtx, closeCancel := context.WithTimeout(itemCtx, 3*time.Second)
					_ = s.cfg.CloseTerminal(closeCtx, ts.ID)
					closeCancel()
				}
			}
		}

		// 2) Execute safe worktree removal (git worktree remove + branch delete + DB cleanup).
		delErr := s.cfg.DeleteWorktree(itemCtx, item.ProjectID, item.WorktreeID, jobSnap.DeleteBranches, jobSnap.ForceDirty)
		cancel()

		if delErr != nil {
			s.updateJobItem(jobID, idx, "failed", delErr.Error())
		} else {
			touchedProjects[item.ProjectID] = true
			s.updateJobItem(jobID, idx, "deleted", "")
		}
	}

	// 3) Run git worktree prune / reconcile on each touched project.
	if s.cfg.PruneProject != nil {
		for pid := range touchedProjects {
			pruneCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			s.cfg.PruneProject(pruneCtx, pid)
			cancel()
		}
	}

	var finalSnap CleanupJobDTO
	_ = lockscope.WithMutexLock(&s.cleanupMu, func() error {
		j, ok := s.cleanupJobs[jobID]
		if !ok {
			return nil
		}
		now := s.cfg.Now()
		j.FinishedAt = &now
		if j.Failed > 0 {
			j.Status = "completed_with_errors"
		} else {
			j.Status = "completed"
		}
		finalSnap = cloneCleanupJob(j)
		return nil
	})
	if finalSnap.ID != "" {
		s.emit("worktree.cleanup_completed", finalSnap)
	}
}

func (s *Service) updateJobItem(jobID string, idx int, status, errMsg string) {
	var snap CleanupJobDTO
	_ = lockscope.WithMutexLock(&s.cleanupMu, func() error {
		j, ok := s.cleanupJobs[jobID]
		if !ok || idx < 0 || idx >= len(j.Items) {
			return nil
		}
		j.Items[idx].Status = status
		j.Items[idx].Error = errMsg
		switch status {
		case "deleted":
			j.Completed++
			j.Deleted++
		case "failed":
			j.Completed++
			j.Failed++
		}
		snap = cloneCleanupJob(j)
		return nil
	})
	if snap.ID != "" {
		s.emit("worktree.cleanup_progress", snap)
	}
}

func (s *Service) emit(kind string, payload any) {
	if s.cfg.PublishLive != nil {
		s.cfg.PublishLive(kind, payload)
	}
}

func cloneCleanupJob(j *CleanupJobDTO) CleanupJobDTO {
	cp := *j
	if j.FinishedAt != nil {
		ts := *j.FinishedAt
		cp.FinishedAt = &ts
	}
	cp.Items = append([]CleanupJobItemDTO(nil), j.Items...)
	return cp
}

// Keep os import used cleanly across build tags.
var _ = os.ErrNotExist

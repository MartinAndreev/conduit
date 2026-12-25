// Package schedules implements the application-layer Global & Project Scheduled
// Tasks service and background scheduler loop (CON-19 / Spec 021) strictly over
// consumer-side ports: calendar/cron scheduling, Read-only Digest vs Action /
// Isolated Worktree -> Draft PR execution, skip vs run-on-wake recovery, durable
// Turso run & token history, and approval-gated `conduit_schedule_edit`.
package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
	"github.com/MartinAndreev/conduit/internal/projectstate"
	domain "github.com/MartinAndreev/conduit/internal/schedules"
)

const (
	EventScheduleUpdated = "schedule.updated"
	EventScheduleDeleted = "schedule.deleted"
	EventScheduleRun     = "schedule.run_recorded"
)

// RunExecutionRequest carries the isolated execution inputs for a due schedule.
type RunExecutionRequest struct {
	RunID         string
	Task          domain.ScheduledTask
	TriggerKind   domain.TriggerKind
	ScheduledFor  *time.Time
}

// RunExecutionResult captures the outcome, isolated thread/worktree IDs,
// optional Draft PR URL, and token/cost usage of one scheduled task run.
type RunExecutionResult struct {
	ThreadID     string
	WorktreeID   string
	DraftPRURL   string
	Summary      string
	InputTokens  int64
	OutputTokens int64
	CostMicroUSD int64
}

// Executor executes a due schedule in either Read-only/Digest mode or
// Action/Isolated Worktree -> Draft PR mode (never touching active user worktrees
// and never merging PRs).
type Executor interface {
	ExecuteReadOnlyDigest(ctx context.Context, req RunExecutionRequest) (RunExecutionResult, error)
	ExecuteActionWorktree(ctx context.Context, req RunExecutionRequest) (RunExecutionResult, error)
}

// NotificationPort emits user-visible notifications when scheduled digests or
// action runs complete or fail.
type NotificationPort interface {
	NotifyScheduleRun(ctx context.Context, run domain.ScheduleRun) error
}

// Config injects all consumer-side ports into the Schedules service.
type Config struct {
	Store         domain.Store
	Executor      Executor
	Notifications NotificationPort
	Telemetry     projectstate.TelemetryStore
	PublishLive   func(kind string, payload any)
	Now           func() time.Time
}

// Service owns scheduled task CRUD, deterministic tick evaluation, wake-policy
// catch-up, isolated execution, and durable run/token history.
type Service struct {
	store         domain.Store
	executor      Executor
	notifications NotificationPort
	telemetry     projectstate.TelemetryStore
	publishLive   func(kind string, payload any)
	now           func() time.Time

	mu           sync.Mutex
	globalPaused bool
	running      bool
	stopCh       chan struct{}
	doneCh       chan struct{}
	activeRuns   map[string]bool
	wg           sync.WaitGroup
}

// NewService constructs a Schedules application service.
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &Service{
		store:         cfg.Store,
		executor:      cfg.Executor,
		notifications: cfg.Notifications,
		telemetry:     cfg.Telemetry,
		publishLive:   cfg.PublishLive,
		now:           nowFn,
		activeRuns:    make(map[string]bool),
	}
}

// CreateScheduleRequest creates a global or project scheduled task.
type CreateScheduleRequest struct {
	Scope            domain.Scope         `json:"scope"`
	ProjectID        string               `json:"project_id,omitempty"`
	Name             string               `json:"name"`
	Prompt           string               `json:"prompt"`
	TargetBotID      string               `json:"target_bot_id,omitempty"`
	TargetThreadID   string               `json:"target_thread_id,omitempty"`
	HarnessID        string               `json:"harness_id,omitempty"`
	ExecutionMode    domain.ExecutionMode `json:"execution_mode"`
	Spec             domain.ScheduleSpec  `json:"spec"`
	WakePolicy       domain.WakePolicy    `json:"wake_policy"`
	WakeGraceSeconds int64                `json:"wake_grace_seconds,omitempty"`
	Enabled          *bool                `json:"enabled,omitempty"`
}

// UpdateScheduleRequest patches fields on an existing scheduled task.
type UpdateScheduleRequest struct {
	ID               string                `json:"id"`
	Name             *string               `json:"name,omitempty"`
	Prompt           *string               `json:"prompt,omitempty"`
	TargetBotID      *string               `json:"target_bot_id,omitempty"`
	TargetThreadID   *string               `json:"target_thread_id,omitempty"`
	HarnessID        *string               `json:"harness_id,omitempty"`
	ExecutionMode    *domain.ExecutionMode `json:"execution_mode,omitempty"`
	Spec             *domain.ScheduleSpec  `json:"spec,omitempty"`
	WakePolicy       *domain.WakePolicy    `json:"wake_policy,omitempty"`
	WakeGraceSeconds *int64                `json:"wake_grace_seconds,omitempty"`
	Enabled          *bool                 `json:"enabled,omitempty"`
	ExpectedVersion  int64                 `json:"expected_version,omitempty"`
}

// Create validates and persists a new scheduled task, computing its initial NextRunAt.
func (s *Service) Create(ctx context.Context, req CreateScheduleRequest) (domain.ScheduledTask, error) {
	if s.store == nil {
		return domain.ScheduledTask{}, errors.New("schedules store is not configured")
	}
	dec := domain.DecideScheduleWrite(domain.WriteFacts{
		Scope:            req.Scope,
		ProjectID:        req.ProjectID,
		Name:             req.Name,
		Prompt:           req.Prompt,
		TargetBotID:      req.TargetBotID,
		ExecutionMode:    req.ExecutionMode,
		Spec:             req.Spec,
		WakePolicy:       req.WakePolicy,
		WakeGraceSeconds: req.WakeGraceSeconds,
	})
	if dec.Kind != domain.DecisionAllowed {
		return domain.ScheduledTask{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}
	schedID, err := id.New("sched")
	if err != nil {
		return domain.ScheduledTask{}, err
	}
	now := s.now().UTC()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	var nextPtr *time.Time
	if next, ok, nerr := domain.ComputeNextOccurrence(dec.NormalizedSpec, now); nerr == nil && ok {
		n := next.UTC()
		nextPtr = &n
	}
	task := domain.ScheduledTask{
		ID:               schedID,
		Scope:            dec.NormalizedScope,
		ProjectID:        strings.TrimSpace(req.ProjectID),
		Name:             strings.TrimSpace(req.Name),
		Prompt:           strings.TrimSpace(req.Prompt),
		TargetBotID:      dec.NormalizedTargetBotID,
		TargetThreadID:   strings.TrimSpace(req.TargetThreadID),
		HarnessID:        strings.TrimSpace(req.HarnessID),
		ExecutionMode:    dec.NormalizedMode,
		Spec:             dec.NormalizedSpec,
		WakePolicy:       dec.NormalizedWakePolicy,
		WakeGraceSeconds: dec.NormalizedWakeGrace,
		Enabled:          enabled,
		NextRunAt:        nextPtr,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	saved, err := s.store.CreateSchedule(ctx, task)
	if err != nil {
		return domain.ScheduledTask{}, err
	}
	s.emit(EventScheduleUpdated, saved)
	return saved, nil
}

// Get returns one scheduled task by ID.
func (s *Service) Get(ctx context.Context, schedID string) (domain.ScheduledTask, error) {
	if s.store == nil {
		return domain.ScheduledTask{}, errors.New("schedules store is not configured")
	}
	return s.store.GetSchedule(ctx, strings.TrimSpace(schedID))
}

// List returns scheduled tasks matching filter.
func (s *Service) List(ctx context.Context, filter domain.ScheduleFilter) ([]domain.ScheduledTask, error) {
	if s.store == nil {
		return nil, errors.New("schedules store is not configured")
	}
	items, err := s.store.ListSchedules(ctx, filter)
	if items == nil {
		items = []domain.ScheduledTask{}
	}
	return items, err
}

// Update modifies a scheduled task and recomputes NextRunAt when timing or enabled changes.
func (s *Service) Update(ctx context.Context, req UpdateScheduleRequest) (domain.ScheduledTask, error) {
	if s.store == nil {
		return domain.ScheduledTask{}, errors.New("schedules store is not configured")
	}
	existing, err := s.store.GetSchedule(ctx, strings.TrimSpace(req.ID))
	if err != nil {
		return domain.ScheduledTask{}, err
	}
	recomputeNext := false
	if req.Name != nil {
		existing.Name = strings.TrimSpace(*req.Name)
	}
	if req.Prompt != nil {
		existing.Prompt = strings.TrimSpace(*req.Prompt)
	}
	if req.TargetBotID != nil {
		existing.TargetBotID = strings.TrimPrefix(strings.TrimSpace(*req.TargetBotID), "@")
	}
	if req.TargetThreadID != nil {
		existing.TargetThreadID = strings.TrimSpace(*req.TargetThreadID)
	}
	if req.HarnessID != nil {
		existing.HarnessID = strings.TrimSpace(*req.HarnessID)
	}
	if req.ExecutionMode != nil {
		existing.ExecutionMode = *req.ExecutionMode
	}
	if req.Spec != nil {
		existing.Spec = *req.Spec
		recomputeNext = true
	}
	if req.WakePolicy != nil {
		existing.WakePolicy = *req.WakePolicy
	}
	if req.WakeGraceSeconds != nil {
		existing.WakeGraceSeconds = *req.WakeGraceSeconds
	}
	if req.Enabled != nil {
		if !existing.Enabled && *req.Enabled {
			recomputeNext = true
		}
		existing.Enabled = *req.Enabled
	}
	now := s.now().UTC()
	if recomputeNext && existing.Enabled {
		if next, ok, nerr := domain.ComputeNextOccurrence(existing.Spec, now); nerr == nil && ok {
			n := next.UTC()
			existing.NextRunAt = &n
		} else if nerr == nil {
			existing.NextRunAt = nil
		}
	}
	existing.UpdatedAt = now
	expectedVer := req.ExpectedVersion
	if expectedVer <= 0 {
		expectedVer = existing.Version
	}
	updated, err := s.store.UpdateSchedule(ctx, existing, expectedVer)
	if err != nil {
		return domain.ScheduledTask{}, err
	}
	s.emit(EventScheduleUpdated, updated)
	return updated, nil
}

// SetEnabled enables or pauses a single scheduled task.
func (s *Service) SetEnabled(ctx context.Context, schedID string, enabled bool) (domain.ScheduledTask, error) {
	return s.Update(ctx, UpdateScheduleRequest{
		ID:      schedID,
		Enabled: &enabled,
	})
}

// Delete removes a scheduled task from Turso.
func (s *Service) Delete(ctx context.Context, schedID string) error {
	if s.store == nil {
		return errors.New("schedules store is not configured")
	}
	idTrim := strings.TrimSpace(schedID)
	if err := s.store.DeleteSchedule(ctx, idTrim); err != nil {
		return err
	}
	s.emit(EventScheduleDeleted, map[string]any{"id": idTrim})
	return nil
}

// ListRuns returns durable execution & skip history (including token/cost metrics).
func (s *Service) ListRuns(ctx context.Context, filter domain.RunFilter) ([]domain.ScheduleRun, error) {
	if s.store == nil {
		return nil, errors.New("schedules store is not configured")
	}
	runs, err := s.store.ListRuns(ctx, filter)
	if runs == nil {
		runs = []domain.ScheduleRun{}
	}
	return runs, err
}

// SetGlobalPaused toggles the global "Pause All Automations" kill switch.
func (s *Service) SetGlobalPaused(paused bool) bool {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.globalPaused = paused
		return nil
	})
	s.emit(EventScheduleUpdated, map[string]any{"global_paused": paused})
	return paused
}

// IsGlobalPaused reports whether all scheduled automations are globally paused.
func (s *Service) IsGlobalPaused() bool {
	var paused bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		paused = s.globalPaused
		return nil
	})
	return paused
}

// StartLoop launches the background scheduler ticker until Shutdown is called.
func (s *Service) StartLoop(interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	var start bool
	var stopCh chan struct{}
	var doneCh chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.running {
			return nil
		}
		s.running = true
		s.stopCh = make(chan struct{})
		s.doneCh = make(chan struct{})
		stopCh = s.stopCh
		doneCh = s.doneCh
		start = true
		return nil
	})
	if !start {
		return
	}
	go func() {
		defer close(doneCh)
		// Recover any runs left in "running" state from a prior daemon crash.
		s.sweepOrphanedRuns(context.Background())
		// Run an initial wake check immediately on daemon startup.
		_, _ = s.tick(context.Background(), true)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				_, _ = s.tick(context.Background(), true)
			}
		}
	}()
}

func (s *Service) sweepOrphanedRuns(ctx context.Context) {
	if s.store == nil {
		return
	}
	sweepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	runs, err := s.store.ListRuns(sweepCtx, domain.RunFilter{Limit: 100})
	if err != nil {
		slog.Warn("schedules startup sweep failed", "error", err)
		return
	}
	now := s.now().UTC()
	for _, r := range runs {
		if r.Status != domain.RunRunning {
			continue
		}
		r.Status = domain.RunFailed
		r.ErrorReason = "interrupted by daemon restart"
		r.FinishedAt = &now
		if _, ferr := s.store.FinishRun(sweepCtx, r); ferr == nil {
			slog.Info("marked orphaned schedule run failed", "run_id", r.ID, "schedule_id", r.ScheduleID)
		}
	}
}

// Shutdown stops the background scheduler loop cleanly within ctx.
func (s *Service) Shutdown(ctx context.Context) error {
	var stopCh chan struct{}
	var doneCh chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if !s.running {
			return nil
		}
		s.running = false
		stopCh = s.stopCh
		doneCh = s.doneCh
		return nil
	})
	if stopCh != nil {
		close(stopCh)
		select {
		case <-doneCh:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	waitDone := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RunNow triggers an immediate manual execution of schedID without altering its
// recurring next_run_at schedule. Execution is detached from the caller's HTTP
// context so a client disconnect never leaves the run stuck in "running" state.
func (s *Service) RunNow(ctx context.Context, schedID string) (domain.ScheduleRun, error) {
	if s.store == nil {
		return domain.ScheduleRun{}, errors.New("schedules store is not configured")
	}
	task, err := s.store.GetSchedule(ctx, strings.TrimSpace(schedID))
	if err != nil {
		return domain.ScheduleRun{}, err
	}
	now := s.now().UTC()
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	defer cancel()
	run := s.executeTask(execCtx, task, domain.TriggerManual, &now)
	return run, nil
}

// Tick evaluates all enabled schedules deterministically at s.now().
// A failure or panic in one task is isolated and never blocks other schedules.
func (s *Service) Tick(ctx context.Context) ([]domain.ScheduleRun, error) {
	return s.tick(ctx, false)
}

func (s *Service) tryMarkActive(schedID string) bool {
	acquired := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.activeRuns == nil {
			s.activeRuns = make(map[string]bool)
		}
		if s.activeRuns[schedID] {
			return nil
		}
		s.activeRuns[schedID] = true
		acquired = true
		return nil
	})
	return acquired
}

func (s *Service) releaseActive(schedID string) {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		delete(s.activeRuns, schedID)
		return nil
	})
}

func (s *Service) tick(ctx context.Context, async bool) ([]domain.ScheduleRun, error) {
	if s.store == nil {
		return nil, errors.New("schedules store is not configured")
	}
	now := s.now().UTC()
	lastHB, _, _ := s.store.ReadLastHeartbeat(ctx)
	globalPaused := s.IsGlobalPaused()

	// Write heartbeat up-front so slow scheduled tasks never delay heartbeat
	// updates and cause subsequent tasks to be falsely classified as missed.
	_ = s.store.WriteLastHeartbeat(ctx, now)

	tasks, err := s.store.ListSchedules(ctx, domain.ScheduleFilter{EnabledOnly: true})
	if err != nil {
		return nil, err
	}

	var recorded []domain.ScheduleRun
	for _, task := range tasks {
		if ctx.Err() != nil {
			break
		}
		dec := domain.DecideScheduleDue(domain.DueFacts{
			Task:          task,
			Now:           now,
			LastHeartbeat: lastHB,
			GlobalPaused:  globalPaused,
		})

		switch dec.Kind {
		case domain.DueNotEnabled:
			continue

		case domain.DueNotYet:
			// Persist initialized next_run_at if it was previously empty.
			if task.NextRunAt == nil && dec.NextRunAt != nil {
				task.NextRunAt = dec.NextRunAt
				task.UpdatedAt = now
				_, _ = s.store.UpdateSchedule(ctx, task, task.Version)
			}
			continue

		case domain.DueCompletedOnce:
			if dec.DisableAfter {
				task.Enabled = false
				task.NextRunAt = nil
				task.UpdatedAt = now
				_, _ = s.store.UpdateSchedule(ctx, task, task.Version)
			}
			continue

		case domain.DueMissedSkip:
			// Advance next_run_at first and record durable skip history.
			task.NextRunAt = dec.NextRunAt
			if dec.DisableAfter {
				task.Enabled = false
			}
			task.LastRunAt = &now
			task.LastRunStatus = domain.RunSkipped
			task.UpdatedAt = now
			if _, uerr := s.store.UpdateSchedule(ctx, task, task.Version); uerr != nil {
				continue
			}
			skipRun := s.recordSkippedRun(ctx, task, dec.ScheduledFor, dec.Reason, now)
			recorded = append(recorded, skipRun)

		case domain.DueRunNow, domain.DueMissedRunOnWake:
			if !s.tryMarkActive(task.ID) {
				// Previous run for this schedule is still active; avoid overlap.
				continue
			}
			// Atomically claim the slot by advancing next_run_at BEFORE execution so
			// overlapping ticks or restarts can never double-fire the same slot.
			task.NextRunAt = dec.NextRunAt
			if dec.DisableAfter {
				task.Enabled = false
			}
			task.LastRunAt = &now
			task.LastRunStatus = domain.RunRunning
			task.UpdatedAt = now
			claimed, uerr := s.store.UpdateSchedule(ctx, task, task.Version)
			if uerr != nil {
				s.releaseActive(task.ID)
				continue
			}
			if async {
				s.wg.Add(1)
				go func(t domain.ScheduledTask, trig domain.TriggerKind, schedFor *time.Time) {
					defer s.wg.Done()
					defer s.releaseActive(t.ID)
					execCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
					defer cancel()
					_ = s.executeTask(execCtx, t, trig, schedFor)
				}(claimed, dec.TriggerKind, dec.ScheduledFor)
			} else {
				run := s.executeTask(ctx, claimed, dec.TriggerKind, dec.ScheduledFor)
				s.releaseActive(claimed.ID)
				recorded = append(recorded, run)
			}
		}
	}

	return recorded, nil
}

func (s *Service) recordSkippedRun(ctx context.Context, task domain.ScheduledTask, scheduledFor *time.Time, reason string, now time.Time) domain.ScheduleRun {
	runID, _ := id.New("srun")
	fin := now
	run := domain.ScheduleRun{
		ID:            runID,
		ScheduleID:    task.ID,
		ScheduleName:  task.Name,
		Scope:         task.Scope,
		ProjectID:     task.ProjectID,
		TargetBotID:   task.TargetBotID,
		TriggerKind:   domain.TriggerScheduled,
		ExecutionMode: task.ExecutionMode,
		Status:        domain.RunSkipped,
		ErrorReason:   truncateString(reason, domain.MaxReasonBytes),
		ScheduledFor:  scheduledFor,
		StartedAt:     now,
		FinishedAt:    &fin,
	}
	if saved, err := s.store.CreateRun(ctx, run); err == nil {
		run = saved
	}
	s.emit(EventScheduleRun, run)
	return run
}

func (s *Service) executeTask(ctx context.Context, task domain.ScheduledTask, trigger domain.TriggerKind, scheduledFor *time.Time) (outRun domain.ScheduleRun) {
	startedAt := s.now().UTC()
	runID, _ := id.New("srun")
	run := domain.ScheduleRun{
		ID:            runID,
		ScheduleID:    task.ID,
		ScheduleName:  task.Name,
		Scope:         task.Scope,
		ProjectID:     task.ProjectID,
		TargetBotID:   task.TargetBotID,
		TriggerKind:   trigger,
		ExecutionMode: task.ExecutionMode,
		Status:        domain.RunRunning,
		ScheduledFor:  scheduledFor,
		StartedAt:     startedAt,
	}
	if saved, err := s.store.CreateRun(ctx, run); err == nil {
		run = saved
	}

	// Isolate panics so one failing automation never crashes or stalls the daemon scheduler.
	var execRes RunExecutionResult
	var execErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				execErr = fmt.Errorf("schedule execution panic: %v", r)
			}
		}()
		if s.executor == nil {
			execErr = errors.New("schedule executor is not configured")
			return
		}
		req := RunExecutionRequest{
			RunID:        run.ID,
			Task:         task,
			TriggerKind:  trigger,
			ScheduledFor: scheduledFor,
		}
		switch task.ExecutionMode {
		case domain.ModeActionWorktree:
			execRes, execErr = s.executor.ExecuteActionWorktree(ctx, req)
		default:
			execRes, execErr = s.executor.ExecuteReadOnlyDigest(ctx, req)
		}
	}()

	finishedAt := s.now().UTC()
	run.ThreadID = execRes.ThreadID
	run.WorktreeID = execRes.WorktreeID
	run.DraftPRURL = execRes.DraftPRURL
	run.InputTokens = max(0, execRes.InputTokens)
	run.OutputTokens = max(0, execRes.OutputTokens)
	run.CostMicroUSD = max(0, execRes.CostMicroUSD)
	run.FinishedAt = &finishedAt

	if execErr != nil {
		run.Status = domain.RunFailed
		run.ErrorReason = truncateString(redaction.Policy{}.Redact(execErr.Error()).Text, domain.MaxReasonBytes)
		slog.Warn("scheduled task execution failed", "schedule_id", task.ID, "run_id", run.ID, "error", run.ErrorReason)
	} else {
		run.Status = domain.RunCompleted
		run.Summary = truncateString(redaction.Policy{}.Redact(execRes.Summary).Text, domain.MaxSummaryBytes)
	}

	// Persist completion state using a fresh detached context so timeouts/cancellations
	// during execution never leave the run stuck in "running" state.
	persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelPersist()

	if finished, err := s.store.FinishRun(persistCtx, run); err == nil {
		run = finished
	}

	// Update schedule last_run_status in Turso (best-effort refresh).
	if latest, gerr := s.store.GetSchedule(persistCtx, task.ID); gerr == nil {
		latest.LastRunAt = &finishedAt
		latest.LastRunStatus = run.Status
		latest.UpdatedAt = finishedAt
		_, _ = s.store.UpdateSchedule(persistCtx, latest, latest.Version)
	}

	// Record token usage in Turso telemetry when project-scoped.
	if s.telemetry != nil && task.ProjectID != "" && (run.InputTokens > 0 || run.OutputTokens > 0 || run.CostMicroUSD > 0) {
		evID, _ := id.New("tel")
		_, _ = s.telemetry.Record(persistCtx, projectstate.TelemetryEvent{
			ID:                     evID,
			ProjectID:              task.ProjectID,
			ThreadID:               run.ThreadID,
			RunID:                  run.ID,
			BotID:                  task.TargetBotID,
			HarnessID:              task.HarnessID,
			EventKind:              projectstate.TelemetryScheduleRun,
			InputTokens:            run.InputTokens,
			OutputTokens:           run.OutputTokens,
			CostMicroUSD:           run.CostMicroUSD,
			DurationMS:             max(0, finishedAt.Sub(startedAt).Milliseconds()),
			RedactionPolicyVersion: "v1",
			ObservedAt:             finishedAt,
		})
	}

	if s.notifications != nil {
		_ = s.notifications.NotifyScheduleRun(ctx, run)
	}
	s.emit(EventScheduleRun, run)
	return run
}

// ScheduleEditApprovalExecutor returns the domainapprovals.ActionExecutor bound
// to `conduit_schedule_edit` so `@assistant` schedule mutations execute strictly
// after explicit 1-click human approval.
func (s *Service) ScheduleEditApprovalExecutor() domainapprovals.ActionExecutor {
	return scheduleEditApprovalExecutor{svc: s}
}

type scheduleEditApprovalExecutor struct {
	svc *Service
}

func (e scheduleEditApprovalExecutor) ExecuteApprovedAction(ctx context.Context, card domainapprovals.ApprovalCard) (domainapprovals.ActionExecutionResult, error) {
	var args struct {
		ScheduleID string `json:"schedule_id"`
		Action     string `json:"action"`
		Cron       string `json:"cron,omitempty"`
		Enabled    *bool  `json:"enabled,omitempty"`
	}
	if err := json.Unmarshal([]byte(card.CanonicalArgsJSON), &args); err != nil {
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: invalid schedule_edit payload: %v", domain.ErrInvalidRequest, err)
	}
	schedID := strings.TrimSpace(args.ScheduleID)
	action := strings.ToLower(strings.TrimSpace(args.Action))

	var out any
	var summary string
	var err error
	switch action {
	case "pause":
		out, err = e.svc.SetEnabled(ctx, schedID, false)
		summary = fmt.Sprintf("Paused schedule %s", schedID)
	case "resume":
		out, err = e.svc.SetEnabled(ctx, schedID, true)
		summary = fmt.Sprintf("Resumed schedule %s", schedID)
	case "delete":
		err = e.svc.Delete(ctx, schedID)
		out = map[string]any{"deleted": true, "schedule_id": schedID}
		summary = fmt.Sprintf("Deleted schedule %s", schedID)
	case "update":
		upd := UpdateScheduleRequest{ID: schedID, Enabled: args.Enabled}
		if strings.TrimSpace(args.Cron) != "" {
			existing, gerr := e.svc.Get(ctx, schedID)
			if gerr != nil {
				return domainapprovals.ActionExecutionResult{}, gerr
			}
			spec := existing.Spec
			spec.Kind = domain.KindCron
			spec.CronExpr = strings.TrimSpace(args.Cron)
			upd.Spec = &spec
		}
		out, err = e.svc.Update(ctx, upd)
		summary = fmt.Sprintf("Updated schedule %s", schedID)
	case "create":
		cronExpr := strings.TrimSpace(args.Cron)
		if cronExpr == "" {
			cronExpr = "0 9 * * 1-5"
		}
		scope := domain.ScopeGlobal
		if strings.TrimSpace(card.ProjectID) != "" {
			scope = domain.ScopeProject
		}
		out, err = e.svc.Create(ctx, CreateScheduleRequest{
			Scope:         scope,
			ProjectID:     strings.TrimSpace(card.ProjectID),
			Name:          schedID,
			Prompt:        "Scheduled task approved via @assistant",
			TargetBotID:   "assistant",
			ExecutionMode: domain.ModeReadOnly,
			Spec:          domain.ScheduleSpec{Kind: domain.KindCron, Timezone: "UTC", CronExpr: cronExpr},
			WakePolicy:    domain.WakePolicySkip,
			Enabled:       args.Enabled,
		})
		summary = fmt.Sprintf("Created schedule %s", schedID)
	default:
		return domainapprovals.ActionExecutionResult{}, fmt.Errorf("%w: unsupported schedule_edit action %q", domain.ErrInvalidRequest, action)
	}
	if err != nil {
		return domainapprovals.ActionExecutionResult{}, err
	}
	raw, _ := json.Marshal(out)
	return domainapprovals.ActionExecutionResult{
		OutputJSON: redaction.Policy{}.Redact(string(raw)).Text,
		Summary:    summary,
	}, nil
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

func truncateString(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes]
}

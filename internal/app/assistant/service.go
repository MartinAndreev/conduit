// Package assistant composes Conduit's @assistant personal orchestrator
// application procedures: immediate local actions (thread summary, bot ping,
// pause/resume thread) and durable deferred chat tasks (after_bot_turn and
// one-shot at_time) with pause-aware holding and bounded background execution.
package assistant

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	domainapprovals "github.com/MartinAndreev/conduit/internal/approvals"
	domain "github.com/MartinAndreev/conduit/internal/assistant"
	"github.com/MartinAndreev/conduit/internal/assistant/rules"
	"github.com/MartinAndreev/conduit/internal/bots"
	botsrules "github.com/MartinAndreev/conduit/internal/bots/rules"
	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/memory/redaction"
)

const (
	EventDeferredTaskCreated = "assistant.deferred_task_created"
	EventDeferredTaskUpdated = "assistant.deferred_task_updated"

	defaultSummaryMessageLimit = 40
	maxSummaryMessageLimit     = 200
	defaultTickerInterval      = 2 * time.Second
)

// Config configures one @assistant orchestrator Service.
type Config struct {
	Store         domain.Store
	Chat          domain.ChatOrchestratorPort
	Notifications domain.NotificationPublisher
	Redactor      redaction.Redactor
	Now           func() time.Time
	NewID         func(prefix string) (string, error)
	PublishLive   func(kind string, payload any)
}

// Service exposes @assistant's immediate orchestrator actions and deferred chat
// task lifecycle procedures.
type Service struct {
	Store         domain.Store
	Chat          domain.ChatOrchestratorPort
	Notifications domain.NotificationPublisher
	Redactor      redaction.Redactor
	Now           func() time.Time
	NewID         func(prefix string) (string, error)
	PublishLive   func(kind string, payload any)

	mu           sync.Mutex
	closed       bool
	tickerCancel context.CancelFunc
	tickerDone   chan struct{}
	runCtx       context.Context
	runCancel    context.CancelFunc
	wg           sync.WaitGroup
}

// NewService constructs a Service with an owned background dispatch lifecycle.
func NewService(cfg Config) *Service {
	runCtx, runCancel := context.WithCancel(context.Background())
	return &Service{
		Store:         cfg.Store,
		Chat:          cfg.Chat,
		Notifications: cfg.Notifications,
		Redactor:      cfg.Redactor,
		Now:           cfg.Now,
		NewID:         cfg.NewID,
		PublishLive:   cfg.PublishLive,
		runCtx:        runCtx,
		runCancel:     runCancel,
	}
}

func (s *Service) ensureLifecycle() context.Context {
	var ctx context.Context
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.runCtx == nil {
			s.runCtx, s.runCancel = context.WithCancel(context.Background())
		}
		ctx = s.runCtx
		return nil
	})
	return ctx
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) newID(prefix string) (string, error) {
	if s.NewID != nil {
		return s.NewID(prefix)
	}
	return id.New(prefix)
}

func (s *Service) redactor() redaction.Redactor {
	if s.Redactor != nil {
		return s.Redactor
	}
	return redaction.Policy{}
}

func (s *Service) emit(kind string, payload any) {
	if s.PublishLive != nil {
		s.PublishLive(kind, payload)
	}
}

// StartTimerLoop launches the bounded background loop polling due `at_time`
// deferred chat tasks. Safe to call once; Shutdown stops and drains it cleanly.
func (s *Service) StartTimerLoop(interval time.Duration) {
	if interval <= 0 {
		interval = defaultTickerInterval
	}
	var tickCtx context.Context
	var tickDone chan struct{}
	var alreadyStarted bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closed || s.tickerCancel != nil {
			alreadyStarted = true
			return nil
		}
		if s.runCtx == nil {
			s.runCtx, s.runCancel = context.WithCancel(context.Background())
		}
		tickCtx, s.tickerCancel = context.WithCancel(s.runCtx)
		tickDone = make(chan struct{})
		s.tickerDone = tickDone
		return nil
	})
	if alreadyStarted {
		return
	}
	go func() {
		defer close(tickDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-tickCtx.Done():
				return
			case <-ticker.C:
				_, _ = s.ProcessDueTimedTasks(tickCtx)
			}
		}
	}()
}

// Shutdown stops the timer loop, cancels in-flight deferred dispatches, and
// waits bounded by ctx for background workers to exit.
func (s *Service) Shutdown(ctx context.Context) error {
	var tickCancel context.CancelFunc
	var tickDone chan struct{}
	var runCancel context.CancelFunc
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.closed = true
		tickCancel = s.tickerCancel
		tickDone = s.tickerDone
		runCancel = s.runCancel
		return nil
	})
	if tickCancel != nil {
		tickCancel()
	}
	if runCancel != nil {
		runCancel()
	}
	done := make(chan struct{})
	go func() {
		if tickDone != nil {
			<-tickDone
		}
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// --- Immediate @assistant orchestrator actions ---

// SummarizeThreadResult is the structured read-only summary returned to @assistant.
type SummarizeThreadResult struct {
	ProjectID        string                `json:"project_id"`
	ThreadID         string                `json:"thread_id"`
	ConversationID   string                `json:"conversation_id"`
	MessageCount     int                   `json:"message_count"`
	Paused           bool                  `json:"paused"`
	PauseReason      string                `json:"pause_reason,omitempty"`
	ActiveThreadBots int                   `json:"active_thread_bots"`
	PendingDeferred  []domain.DeferredTask `json:"pending_deferred_tasks,omitempty"`
	Summary          string                `json:"summary"`
}

// SummarizeThread builds a bounded, redacted summary of the thread's group chat
// (strictly excluding Thread Private DMs) plus current pause and deferred state.
func (s *Service) SummarizeThread(ctx context.Context, projectID, threadID string, messageLimit int) (SummarizeThreadResult, error) {
	if s.Chat == nil {
		return SummarizeThreadResult{}, fmt.Errorf("%w: chat orchestrator port is not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	if pid == "" || tid == "" {
		return SummarizeThreadResult{}, fmt.Errorf("%w: project_id and thread_id are required", domain.ErrInvalidRequest)
	}
	if messageLimit <= 0 {
		messageLimit = defaultSummaryMessageLimit
	}
	if messageLimit > maxSummaryMessageLimit {
		messageLimit = maxSummaryMessageLimit
	}

	view, err := s.Chat.GetThreadSnapshot(ctx, pid, tid, messageLimit)
	if err != nil {
		return SummarizeThreadResult{}, err
	}

	var deferred []domain.DeferredTask
	if s.Store != nil {
		deferred, _ = s.Store.ListDeferredTasks(ctx, domain.DeferredTaskFilter{
			ProjectID: pid,
			ThreadID:  tid,
			Statuses:  []domain.TaskStatus{domain.StatusPending, domain.StatusWaitingResume},
			Limit:     domain.MaxPendingTasksPerThread,
		})
	}

	summary := domainchat.BuildExtractiveCompactionSummary(view.LatestCompaction, view.Messages, 8*1024)
	if strings.TrimSpace(summary) == "" {
		summary = "No messages recorded in this thread yet."
	}
	return SummarizeThreadResult{
		ProjectID:        pid,
		ThreadID:         tid,
		ConversationID:   view.Conversation.ID,
		MessageCount:     len(view.Messages),
		Paused:           view.Settings.Paused,
		PauseReason:      view.Settings.PauseReason,
		ActiveThreadBots: view.ActiveThreadBots,
		PendingDeferred:  deferred,
		Summary:          summary,
	}, nil
}

// PingBotRequest pings or reminds a target bot in the thread's group chat.
type PingBotRequest struct {
	ProjectID string
	ThreadID  string
	FromBotID string
	TargetBot string
	Message   string
}

// PingBotResult reports the dispatched reminder message.
type PingBotResult struct {
	MessageID string     `json:"message_id"`
	TargetBot bots.BotID `json:"target_bot"`
	Status    string     `json:"status"`
	Reply     string     `json:"reply,omitempty"`
}

// PingBot immediately sends a targeted reminder/ping to target_bot in the
// thread's group chat, respecting thread and global pause controls.
func (s *Service) PingBot(ctx context.Context, req PingBotRequest) (PingBotResult, error) {
	if s.Chat == nil {
		return PingBotResult{}, fmt.Errorf("%w: chat orchestrator port is not configured", domain.ErrInvalidRequest)
	}
	pid := strings.TrimSpace(req.ProjectID)
	tid := strings.TrimSpace(req.ThreadID)
	target, ok := botsrules.NormalizeBotID(req.TargetBot)
	msgText := strings.TrimSpace(req.Message)
	if pid == "" || tid == "" || !ok || msgText == "" {
		return PingBotResult{}, fmt.Errorf("%w: project_id, thread_id, valid target_bot, and message are required", domain.ErrInvalidRequest)
	}
	from := strings.TrimSpace(req.FromBotID)
	if from == "" {
		from = "assistant"
	}
	redMsg := s.redactor().Redact(msgText).Text
	prompt := fmt.Sprintf("@%s [Reminder from @%s]: %s", target, strings.TrimPrefix(from, "@"), redMsg)

	reply, err := s.Chat.DispatchTargetBot(ctx, domain.DispatchTargetBotRequest{
		ProjectID:   pid,
		ThreadID:    tid,
		TargetBotID: target,
		AuthorID:    from,
		Prompt:      prompt,
	})
	if err != nil {
		return PingBotResult{}, err
	}
	return PingBotResult{
		MessageID: reply.ID,
		TargetBot: target,
		Status:    "delivered",
		Reply:     reply.Content,
	}, nil
}

// PauseThread immediately pauses bots in (projectID, threadID) and records a
// durable notification.
func (s *Service) PauseThread(ctx context.Context, projectID, threadID, reason string, cancelActive bool) (domainchat.ThreadSettings, int, error) {
	if s.Chat == nil {
		return domainchat.ThreadSettings{}, 0, fmt.Errorf("%w: chat orchestrator port is not configured", domain.ErrInvalidRequest)
	}
	if strings.TrimSpace(reason) == "" {
		reason = "paused by @assistant"
	}
	settings, canceled, err := s.Chat.PauseThread(ctx, projectID, threadID, reason, cancelActive)
	if err != nil {
		return domainchat.ThreadSettings{}, 0, err
	}
	s.publishNotification(ctx, domainapprovals.Notification{
		ProjectID: settings.ProjectID,
		ThreadID:  settings.ThreadID,
		Kind:      domainapprovals.NotificationThreadPaused,
		Severity:  domainapprovals.SeverityWarning,
		Title:     "Thread paused",
		Body:      fmt.Sprintf("Thread %s paused: %s (canceled turns: %d)", settings.ThreadID, settings.PauseReason, canceled),
	})
	return settings, canceled, nil
}

// ResumeThread resumes bots in (projectID, threadID) and dispatches any
// deferred tasks held in `waiting_resume`.
func (s *Service) ResumeThread(ctx context.Context, projectID, threadID string) (domainchat.ThreadSettings, error) {
	if s.Chat == nil {
		return domainchat.ThreadSettings{}, fmt.Errorf("%w: chat orchestrator port is not configured", domain.ErrInvalidRequest)
	}
	settings, err := s.Chat.ResumeThread(ctx, projectID, threadID)
	if err != nil {
		return domainchat.ThreadSettings{}, err
	}
	_, _ = s.OnThreadResumed(ctx, settings.ProjectID, settings.ThreadID)
	return settings, nil
}

// --- Durable deferred chat tasks ---

// DeferTaskRequest creates one durable deferred chat task.
type DeferTaskRequest struct {
	ProjectID        string             `json:"project_id"`
	ThreadID         string             `json:"thread_id"`
	RequestedByActor domain.ActorKind   `json:"requested_by_actor,omitempty"`
	RequestedByID    string             `json:"requested_by_id,omitempty"`
	TriggerKind      domain.TriggerKind `json:"trigger_kind"`
	TriggerBotID     string             `json:"trigger_bot_id,omitempty"`
	RunAt            *time.Time         `json:"run_at,omitempty"`
	DelaySeconds     int64              `json:"delay_seconds,omitempty"`
	TargetBotID      string             `json:"target_bot_id"`
	Prompt           string             `json:"prompt"`
}

// DeferTask validates and persists one durable deferred chat task.
func (s *Service) DeferTask(ctx context.Context, req DeferTaskRequest) (domain.DeferredTask, error) {
	if s.Store == nil {
		return domain.DeferredTask{}, fmt.Errorf("%w: assistant store is not configured", domain.ErrInvalidRequest)
	}
	now := s.now()
	actor := req.RequestedByActor
	if actor == "" {
		actor = domain.ActorHuman
	}
	actorID := strings.TrimSpace(req.RequestedByID)
	if actorID == "" {
		actorID = "human"
	}

	runAt := req.RunAt
	if req.TriggerKind == domain.TriggerAtTime && runAt == nil && req.DelaySeconds > 0 {
		t := now.Add(time.Duration(req.DelaySeconds) * time.Second)
		runAt = &t
	}
	if runAt != nil {
		t := runAt.UTC()
		runAt = &t
	}

	pendingCount, err := s.Store.CountPendingDeferredTasks(ctx, strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.ThreadID))
	if err != nil {
		return domain.DeferredTask{}, err
	}

	redPrompt := s.redactor().Redact(strings.TrimSpace(req.Prompt))
	dec := rules.DecideDeferTask(rules.DeferTaskFacts{
		Now:                 now,
		ProjectID:           strings.TrimSpace(req.ProjectID),
		ThreadID:            strings.TrimSpace(req.ThreadID),
		RequestedByActor:    actor,
		RequestedByID:       actorID,
		TriggerKind:         req.TriggerKind,
		TriggerBotID:        req.TriggerBotID,
		RunAt:               runAt,
		TargetBotID:         req.TargetBotID,
		Prompt:              redPrompt.Text,
		CurrentPendingCount: pendingCount,
	})
	switch dec.Kind {
	case rules.DeferLimitReached:
		return domain.DeferredTask{}, fmt.Errorf("%w: %s", domain.ErrLimitReached, dec.Reason)
	case rules.DeferInvalidFacts:
		return domain.DeferredTask{}, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}

	convID := ""
	if s.Chat != nil {
		if conv, cerr := s.Chat.OpenGroupChat(ctx, strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.ThreadID)); cerr == nil {
			convID = conv.ID
		}
	}

	taskID, err := s.newID("defer")
	if err != nil {
		return domain.DeferredTask{}, err
	}
	saved, err := s.Store.CreateDeferredTask(ctx, domain.DeferredTask{
		ID:                     taskID,
		ProjectID:              strings.TrimSpace(req.ProjectID),
		ThreadID:               strings.TrimSpace(req.ThreadID),
		ConversationID:         convID,
		RequestedByActor:       actor,
		RequestedByID:          actorID,
		TriggerKind:            req.TriggerKind,
		TriggerBotID:           dec.TriggerBotID,
		RunAt:                  runAt,
		TargetBotID:            dec.TargetBotID,
		Prompt:                 redPrompt.Text,
		Status:                 domain.StatusPending,
		RedactionPolicyVersion: redPrompt.PolicyVersion,
		Version:                1,
		CreatedAt:              now,
		UpdatedAt:              now,
	})
	if err != nil {
		return domain.DeferredTask{}, err
	}
	s.emit(EventDeferredTaskCreated, saved)
	return saved, nil
}

// GetDeferredTask returns one durable deferred task by ID.
func (s *Service) GetDeferredTask(ctx context.Context, id string) (domain.DeferredTask, error) {
	if s.Store == nil {
		return domain.DeferredTask{}, fmt.Errorf("%w: assistant store is not configured", domain.ErrInvalidRequest)
	}
	task, found, err := s.Store.GetDeferredTask(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.DeferredTask{}, err
	}
	if !found {
		return domain.DeferredTask{}, fmt.Errorf("%w: deferred task %q", domain.ErrNotFound, id)
	}
	return task, nil
}

// ListDeferredTasks returns durable deferred chat tasks matching filter.
func (s *Service) ListDeferredTasks(ctx context.Context, filter domain.DeferredTaskFilter) ([]domain.DeferredTask, error) {
	if s.Store == nil {
		return nil, fmt.Errorf("%w: assistant store is not configured", domain.ErrInvalidRequest)
	}
	return s.Store.ListDeferredTasks(ctx, filter)
}

// CancelDeferredTask cancels one pending or waiting_resume deferred task
// idempotently.
func (s *Service) CancelDeferredTask(ctx context.Context, id, reason string) (domain.DeferredTask, error) {
	if s.Store == nil {
		return domain.DeferredTask{}, fmt.Errorf("%w: assistant store is not configured", domain.ErrInvalidRequest)
	}
	task, err := s.GetDeferredTask(ctx, id)
	if err != nil {
		return domain.DeferredTask{}, err
	}
	dec := rules.DecideCancelDeferredTask(task.Status)
	switch dec.Kind {
	case rules.CancelAlreadyCancelled:
		return task, nil
	case rules.CancelConflict:
		return task, fmt.Errorf("%w: %s", domain.ErrConflict, dec.Reason)
	case rules.CancelInvalidFacts:
		return task, fmt.Errorf("%w: %s", domain.ErrInvalidRequest, dec.Reason)
	}
	now := s.now()
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "cancelled by user"
	}
	cleanReason = domainapprovals.TruncateUTF8Bytes(s.redactor().Redact(cleanReason).Text, domain.MaxReasonBytes)
	updated, ok, err := s.Store.TransitionDeferredTask(ctx, domain.TaskTransitionRequest{
		ID:              task.ID,
		ExpectedVersion: task.Version,
		NewStatus:       domain.StatusCancelled,
		StatusReason:    cleanReason,
		CompletedAt:     &now,
		UpdatedAt:       now,
	})
	if err != nil {
		return domain.DeferredTask{}, err
	}
	if !ok {
		return domain.DeferredTask{}, fmt.Errorf("%w: deferred task changed concurrently", domain.ErrConflict)
	}
	s.emit(EventDeferredTaskUpdated, updated)
	return updated, nil
}

// BotTurnOutcome reports completion of one bot turn in a thread's group chat
// so matching `after_bot_turn` deferred tasks fire, hold on pause, or cancel
// on failure.
type BotTurnOutcome struct {
	ProjectID string
	ThreadID  string
	BotID     bots.BotID
	Success   bool
	ErrorText string
}

// OnBotTurnCompleted evaluates all pending `after_bot_turn` deferred tasks
// waiting on outcome.BotID in (outcome.ProjectID, outcome.ThreadID).
// Returns the number of tasks dispatched or transitioned.
func (s *Service) OnBotTurnCompleted(ctx context.Context, outcome BotTurnOutcome) (int, error) {
	if s.Store == nil || strings.TrimSpace(outcome.ProjectID) == "" || strings.TrimSpace(outcome.ThreadID) == "" || outcome.BotID == "" {
		return 0, nil
	}
	tasks, err := s.Store.ListDeferredTasks(ctx, domain.DeferredTaskFilter{
		ProjectID:    outcome.ProjectID,
		ThreadID:     outcome.ThreadID,
		Statuses:     []domain.TaskStatus{domain.StatusPending},
		TriggerKind:  domain.TriggerAfterBotTurn,
		TriggerBotID: outcome.BotID,
		Limit:        domain.MaxPendingTasksPerThread,
	})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}

	threadPaused, globalPaused := s.checkPaused(ctx, outcome.ProjectID, outcome.ThreadID)
	now := s.now()
	handled := 0
	for _, task := range tasks {
		dec := rules.DecideDeferredTrigger(rules.DeferredTriggerFacts{
			Now:             now,
			TaskStatus:      task.Status,
			TriggerKind:     task.TriggerKind,
			TriggerBotID:    task.TriggerBotID,
			RunAt:           task.RunAt,
			EventBotID:      outcome.BotID,
			EventBotSuccess: outcome.Success,
			EventIsBotTurn:  true,
			ThreadPaused:    threadPaused,
			GlobalPaused:    globalPaused,
		})
		if s.applyTriggerDecision(ctx, task, dec, now, outcome.ErrorText) {
			handled++
		}
	}
	return handled, nil
}

// OnThreadResumed dispatches any `waiting_resume` deferred tasks in
// (projectID, threadID) once both thread and global pause are clear.
func (s *Service) OnThreadResumed(ctx context.Context, projectID, threadID string) (int, error) {
	if s.Store == nil {
		return 0, nil
	}
	tasks, err := s.Store.ListDeferredTasks(ctx, domain.DeferredTaskFilter{
		ProjectID: strings.TrimSpace(projectID),
		ThreadID:  strings.TrimSpace(threadID),
		Statuses:  []domain.TaskStatus{domain.StatusWaitingResume},
		Limit:     domain.MaxPendingTasksPerThread,
	})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	return s.resumeWaitingTasks(ctx, tasks), nil
}

// OnGlobalResumed dispatches all `waiting_resume` deferred tasks across threads
// whose individual thread pause is also clear.
func (s *Service) OnGlobalResumed(ctx context.Context) (int, error) {
	if s.Store == nil {
		return 0, nil
	}
	tasks, err := s.Store.ListDeferredTasks(ctx, domain.DeferredTaskFilter{
		Statuses: []domain.TaskStatus{domain.StatusWaitingResume},
		Limit:    100,
	})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	return s.resumeWaitingTasks(ctx, tasks), nil
}

func (s *Service) resumeWaitingTasks(ctx context.Context, tasks []domain.DeferredTask) int {
	now := s.now()
	handled := 0
	for _, task := range tasks {
		threadPaused, globalPaused := s.checkPaused(ctx, task.ProjectID, task.ThreadID)
		dec := rules.DecideDeferredTrigger(rules.DeferredTriggerFacts{
			Now:           now,
			TaskStatus:    task.Status,
			TriggerKind:   task.TriggerKind,
			TriggerBotID:  task.TriggerBotID,
			RunAt:         task.RunAt,
			EventIsResume: true,
			ThreadPaused:  threadPaused,
			GlobalPaused:  globalPaused,
		})
		if s.applyTriggerDecision(ctx, task, dec, now, "") {
			handled++
		}
	}
	return handled
}

// ProcessDueTimedTasks evaluates all pending `at_time` deferred tasks with
// `run_at <= now` and dispatches or holds them according to pause state.
func (s *Service) ProcessDueTimedTasks(ctx context.Context) (int, error) {
	if s.Store == nil {
		return 0, nil
	}
	now := s.now()
	tasks, err := s.Store.ListDeferredTasks(ctx, domain.DeferredTaskFilter{
		Statuses:    []domain.TaskStatus{domain.StatusPending},
		TriggerKind: domain.TriggerAtTime,
		DueBefore:   &now,
		Limit:       50,
	})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	handled := 0
	for _, task := range tasks {
		threadPaused, globalPaused := s.checkPaused(ctx, task.ProjectID, task.ThreadID)
		dec := rules.DecideDeferredTrigger(rules.DeferredTriggerFacts{
			Now:          now,
			TaskStatus:   task.Status,
			TriggerKind:  task.TriggerKind,
			RunAt:        task.RunAt,
			ThreadPaused: threadPaused,
			GlobalPaused: globalPaused,
		})
		if s.applyTriggerDecision(ctx, task, dec, now, "") {
			handled++
		}
	}
	return handled, nil
}

func (s *Service) checkPaused(ctx context.Context, projectID, threadID string) (threadPaused, globalPaused bool) {
	if s.Chat == nil {
		return false, false
	}
	globalPaused = s.Chat.IsGlobalPaused()
	if st, err := s.Chat.GetThreadSettings(ctx, projectID, threadID); err == nil {
		threadPaused = st.Paused
	}
	return threadPaused, globalPaused
}

func (s *Service) applyTriggerDecision(ctx context.Context, task domain.DeferredTask, dec domain.DeferredTriggerDecision, now time.Time, errText string) bool {
	switch dec.Kind {
	case rules.TriggerCancelOnBotFailure:
		reason := dec.Reason
		if strings.TrimSpace(errText) != "" {
			reason = fmt.Sprintf("%s: %s", reason, s.redactor().Redact(errText).Text)
		}
		reason = domainapprovals.TruncateUTF8Bytes(reason, domain.MaxReasonBytes)
		updated, ok, err := s.Store.TransitionDeferredTask(ctx, domain.TaskTransitionRequest{
			ID:              task.ID,
			ExpectedVersion: task.Version,
			NewStatus:       domain.StatusCancelled,
			StatusReason:    reason,
			CompletedAt:     &now,
			UpdatedAt:       now,
		})
		if err != nil || !ok {
			return false
		}
		s.emit(EventDeferredTaskUpdated, updated)
		s.publishNotification(ctx, domainapprovals.Notification{
			ProjectID:      updated.ProjectID,
			ThreadID:       updated.ThreadID,
			ConversationID: updated.ConversationID,
			Kind:           domainapprovals.NotificationDeferredTaskFailed,
			Severity:       domainapprovals.SeverityWarning,
			Title:          fmt.Sprintf("Deferred task cancelled (@%s)", updated.TargetBotID),
			Body:           fmt.Sprintf("Trigger bot @%s failed; skipped deferred task for @%s: %s", updated.TriggerBotID, updated.TargetBotID, reason),
			DeferredTaskID: updated.ID,
		})
		return true

	case rules.TriggerHoldPaused:
		if task.Status == domain.StatusWaitingResume {
			return false
		}
		updated, ok, err := s.Store.TransitionDeferredTask(ctx, domain.TaskTransitionRequest{
			ID:              task.ID,
			ExpectedVersion: task.Version,
			NewStatus:       domain.StatusWaitingResume,
			StatusReason:    dec.Reason,
			UpdatedAt:       now,
		})
		if err != nil || !ok {
			return false
		}
		s.emit(EventDeferredTaskUpdated, updated)
		return true

	case rules.TriggerDispatchNow:
		claimed, ok, err := s.Store.TransitionDeferredTask(ctx, domain.TaskTransitionRequest{
			ID:              task.ID,
			ExpectedVersion: task.Version,
			NewStatus:       domain.StatusRunning,
			StatusReason:    dec.Reason,
			TriggeredAt:     &now,
			UpdatedAt:       now,
		})
		if err != nil || !ok {
			return false
		}
		s.emit(EventDeferredTaskUpdated, claimed)
		s.launchDeferredDispatch(claimed)
		return true

	default:
		return false
	}
}

func (s *Service) launchDeferredDispatch(task domain.DeferredTask) {
	runCtx := s.ensureLifecycle()
	var closed bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		closed = s.closed
		if !closed {
			s.wg.Add(1)
		}
		return nil
	})
	if closed {
		return
	}
	go func() {
		defer s.wg.Done()
		s.executeDeferredTask(runCtx, task)
	}()
}

func (s *Service) executeDeferredTask(ctx context.Context, task domain.DeferredTask) {
	if s.Chat == nil {
		s.finishDeferredTask(task, domain.StatusFailed, "chat orchestrator port is not configured", "")
		return
	}
	prompt := fmt.Sprintf("@%s %s", task.TargetBotID, task.Prompt)
	msg, err := s.Chat.DispatchTargetBot(ctx, domain.DispatchTargetBotRequest{
		ProjectID:   task.ProjectID,
		ThreadID:    task.ThreadID,
		TargetBotID: task.TargetBotID,
		AuthorID:    "assistant",
		Prompt:      prompt,
	})
	if err != nil {
		s.finishDeferredTask(task, domain.StatusFailed, s.redactor().Redact(err.Error()).Text, "")
		return
	}
	s.finishDeferredTask(task, domain.StatusCompleted, "deferred task executed", msg.ID)
}

func (s *Service) finishDeferredTask(task domain.DeferredTask, status domain.TaskStatus, reason, msgID string) {
	persistCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	finished := s.now()
	updated, ok, err := s.Store.TransitionDeferredTask(persistCtx, domain.TaskTransitionRequest{
		ID:              task.ID,
		ExpectedVersion: task.Version,
		NewStatus:       status,
		StatusReason:    domainapprovals.TruncateUTF8Bytes(reason, domain.MaxReasonBytes),
		TriggeredAt:     task.TriggeredAt,
		CompletedAt:     &finished,
		ResultMessageID: msgID,
		UpdatedAt:       finished,
	})
	if err != nil || !ok {
		return
	}
	s.emit(EventDeferredTaskUpdated, updated)
	if status == domain.StatusCompleted {
		s.publishNotification(persistCtx, domainapprovals.Notification{
			ProjectID:      updated.ProjectID,
			ThreadID:       updated.ThreadID,
			ConversationID: updated.ConversationID,
			Kind:           domainapprovals.NotificationDeferredTaskTriggered,
			Severity:       domainapprovals.SeverityInfo,
			Title:          fmt.Sprintf("Deferred task ran (@%s)", updated.TargetBotID),
			Body:           fmt.Sprintf("Executed deferred task for @%s: %s", updated.TargetBotID, updated.Prompt),
			DeferredTaskID: updated.ID,
		})
	} else {
		s.publishNotification(persistCtx, domainapprovals.Notification{
			ProjectID:      updated.ProjectID,
			ThreadID:       updated.ThreadID,
			ConversationID: updated.ConversationID,
			Kind:           domainapprovals.NotificationDeferredTaskFailed,
			Severity:       domainapprovals.SeverityWarning,
			Title:          fmt.Sprintf("Deferred task failed (@%s)", updated.TargetBotID),
			Body:           fmt.Sprintf("Deferred task for @%s failed: %s", updated.TargetBotID, updated.StatusReason),
			DeferredTaskID: updated.ID,
		})
	}
}

func (s *Service) publishNotification(ctx context.Context, notif domainapprovals.Notification) {
	if s.Notifications == nil {
		return
	}
	_, _ = s.Notifications.CreateNotification(ctx, notif)
}

// WaitIdle blocks until all in-flight deferred task dispatches complete or ctx
// expires (useful in deterministic integration tests).
func (s *Service) WaitIdle(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

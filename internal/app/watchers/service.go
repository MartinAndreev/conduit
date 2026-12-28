// Package watchers implements Conduit's CON-31 one-shot agent watchers and
// self-wake timers service with bounded active PR/CI polling and Pause Bots
// enforcement.
package watchers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/id"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/watchers"
)

const (
	EventWatcherCreated   = "watcher.created"
	EventWatcherUpdated   = "watcher.updated"
	EventWatcherTriggered = "watcher.triggered"
	EventWatcherCancelled = "watcher.cancelled"
	EventWatcherExpired   = "watcher.expired"

	watchersFileName      = "watchers.json"
	defaultPRPollInterval = 25 * time.Second
)

// ChatWakePort wakes a target bot inside a thread and checks Pause Bots state.
type ChatWakePort interface {
	WakeBot(ctx context.Context, projectID, threadID, targetBotID, prompt string) error
	IsThreadPaused(ctx context.Context, projectID, threadID string) bool
}

// PRCIPort checks the live CI state of a specific PR when watched.
type PRCIPort interface {
	CheckPRCI(ctx context.Context, projectID, threadID string, prNumber int) (overall string, summary string, err error)
}

// TerminalPort checks whether a watched terminal tab is idle or matched output.
type TerminalPort interface {
	CheckTerminal(ctx context.Context, terminalID, pattern string) (matched bool, detail string, err error)
}

type Config struct {
	DataDir        string
	Chat           ChatWakePort
	PRCI           PRCIPort
	Terminal       TerminalPort
	PublishLive    func(kind string, payload any)
	Now            func() time.Time
	PRPollInterval time.Duration
}

type Service struct {
	dataDir        string
	chat           ChatWakePort
	prCI           PRCIPort
	terminal       TerminalPort
	publishLive    func(kind string, payload any)
	now            func() time.Time
	prPollInterval time.Duration

	mu          sync.Mutex
	watchers    []domain.Watcher
	lastPRCheck map[string]time.Time
	loopCancel  context.CancelFunc
	loopDone    chan struct{}
	wg          sync.WaitGroup
}

func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	pollInt := cfg.PRPollInterval
	if pollInt <= 0 {
		pollInt = defaultPRPollInterval
	}
	s := &Service{
		dataDir:        strings.TrimSpace(cfg.DataDir),
		chat:           cfg.Chat,
		prCI:           cfg.PRCI,
		terminal:       cfg.Terminal,
		publishLive:    cfg.PublishLive,
		now:            nowFn,
		prPollInterval: pollInt,
		lastPRCheck:    make(map[string]time.Time),
	}
	s.loadPersisted()
	return s
}

func (s *Service) StartLoop(interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	var ctx context.Context
	var done chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.loopCancel != nil {
			return nil
		}
		ctx, s.loopCancel = context.WithCancel(context.Background())
		done = make(chan struct{})
		s.loopDone = done
		return nil
	})
	if ctx == nil {
		return
	}
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.tick(ctx, true)
			}
		}
	}()
}

func (s *Service) Stop() {
	var cancel context.CancelFunc
	var done chan struct{}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		cancel = s.loopCancel
		done = s.loopDone
		s.loopCancel = nil
		s.loopDone = nil
		return nil
	})
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

type CreateRequest struct {
	ProjectID        string
	ThreadID         string
	ConversationID   string
	RequestedByBotID string
	TargetBotID      string
	Kind             domain.Kind
	Prompt           string
	DelaySeconds     int
	RunAt            *time.Time
	TTLSeconds       int
	PRNumber         int
	CICondition      domain.CICondition
	TriggerBotID     string
	TerminalID       string
	OutputPattern    string
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (domain.Watcher, error) {
	now := s.now().UTC()
	var activeCount int
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, w := range s.watchers {
			if w.ProjectID == strings.TrimSpace(req.ProjectID) && w.ThreadID == strings.TrimSpace(req.ThreadID) && w.IsOpen() {
				activeCount++
			}
		}
		return nil
	})

	dec := domain.DecideCreateWatcher(domain.CreateFacts{
		ProjectID:        req.ProjectID,
		ThreadID:         req.ThreadID,
		RequestedByBotID: req.RequestedByBotID,
		TargetBotID:      req.TargetBotID,
		Kind:             req.Kind,
		Prompt:           req.Prompt,
		DelaySeconds:     req.DelaySeconds,
		RunAt:            req.RunAt,
		TTLSeconds:       req.TTLSeconds,
		PRNumber:         req.PRNumber,
		CICondition:      req.CICondition,
		TriggerBotID:     req.TriggerBotID,
		TerminalID:       req.TerminalID,
		OutputPattern:    req.OutputPattern,
		ActiveInThread:   activeCount,
		Now:              now,
	})
	if !dec.Allowed {
		if dec.LimitReached {
			return domain.Watcher{}, fmt.Errorf("%w: %s", domain.ErrLimitReached, dec.Reason)
		}
		return domain.Watcher{}, fmt.Errorf("%w: %s", domain.ErrInvalidWatcher, dec.Reason)
	}
	wid, err := id.New("watch")
	if err != nil {
		return domain.Watcher{}, err
	}
	w := dec.Normalized
	w.ID = wid
	w.ConversationID = strings.TrimSpace(req.ConversationID)

	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.watchers = append(s.watchers, w)
		s.pruneOldLocked()
		return nil
	})
	s.persist()
	s.emit(EventWatcherCreated, w)
	return w, nil
}

func (s *Service) List(projectID, threadID string, includeClosed bool) []domain.Watcher {
	pid := strings.TrimSpace(projectID)
	tid := strings.TrimSpace(threadID)
	var out []domain.Watcher
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for _, w := range s.watchers {
			if pid != "" && w.ProjectID != pid {
				continue
			}
			if tid != "" && w.ThreadID != tid {
				continue
			}
			if !includeClosed && !w.IsOpen() {
				continue
			}
			out = append(out, w)
		}
		return nil
	})
	if out == nil {
		return []domain.Watcher{}
	}
	return out
}

func (s *Service) Cancel(watcherID, reason string) (domain.Watcher, error) {
	wid := strings.TrimSpace(watcherID)
	now := s.now().UTC()
	var updated domain.Watcher
	found := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.watchers {
			if s.watchers[i].ID == wid {
				found = true
				if s.watchers[i].IsOpen() {
					s.watchers[i].Status = domain.StatusCancelled
					s.watchers[i].StatusDetail = strings.TrimSpace(reason)
					if s.watchers[i].StatusDetail == "" {
						s.watchers[i].StatusDetail = "cancelled"
					}
					s.watchers[i].UpdatedAt = now
				}
				updated = s.watchers[i]
				break
			}
		}
		return nil
	})
	if !found {
		return domain.Watcher{}, domain.ErrNotFound
	}
	s.persist()
	s.emit(EventWatcherCancelled, updated)
	return updated, nil
}

// OnBotTurnCompleted evaluates any open `bot_turn` watchers in the thread.
func (s *Service) OnBotTurnCompleted(ctx context.Context, projectID, threadID, completedBotID string) {
	now := s.now().UTC()
	open := s.List(projectID, threadID, false)
	for _, w := range open {
		if w.Kind != domain.KindBotTurn {
			continue
		}
		paused := s.isPaused(ctx, w.ProjectID, w.ThreadID)
		dec := domain.DecideBotTurnEval(w, completedBotID, now, paused)
		s.applyEval(ctx, w, dec, now, "", false)
	}
}

// OnThreadResumed releases any watchers held in `waiting_resume`.
func (s *Service) OnThreadResumed(ctx context.Context, projectID, threadID string) {
	now := s.now().UTC()
	open := s.List(projectID, threadID, false)
	for _, w := range open {
		if w.Status != domain.StatusWaitingResume {
			continue
		}
		s.fireWatcher(ctx, w, now, w.StatusDetail, false)
	}
}

// Tick evaluates timers, active PR CI watchers (bounded poll interval),
// terminal idle watchers, and TTL expirations.
func (s *Service) Tick(ctx context.Context) {
	s.tick(ctx, false)
}

func (s *Service) tick(ctx context.Context, async bool) {
	now := s.now().UTC()
	open := s.List("", "", false)
	for _, w := range open {
		if !w.ExpiresAt.IsZero() && now.After(w.ExpiresAt) {
			s.expireWatcher(w, now, "watcher TTL expired")
			continue
		}
		paused := s.isPaused(ctx, w.ProjectID, w.ThreadID)
		switch w.Kind {
		case domain.KindTimer:
			dec := domain.DecideTimerEval(w, now, paused)
			s.applyEval(ctx, w, dec, now, "", async)
		case domain.KindPRCI:
			if s.prCI == nil {
				continue
			}
			if !s.shouldPollPR(w.ID, now) {
				continue
			}
			overall, summary, err := s.prCI.CheckPRCI(ctx, w.ProjectID, w.ThreadID, w.PRNumber)
			if err != nil {
				continue
			}
			dec := domain.DecidePRCIEval(w, overall, now, paused)
			s.applyEval(ctx, w, dec, now, summary, async)
		case domain.KindTerminalIdle:
			if s.terminal == nil {
				continue
			}
			matched, detail, err := s.terminal.CheckTerminal(ctx, w.TerminalID, w.OutputPattern)
			if err != nil || !matched {
				continue
			}
			if paused {
				s.holdWatcher(w, now, detail)
			} else {
				s.fireWatcher(ctx, w, now, detail, async)
			}
		}
	}
}

func (s *Service) shouldPollPR(watcherID string, now time.Time) bool {
	allowed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		last, ok := s.lastPRCheck[watcherID]
		if !ok || now.Sub(last) >= s.prPollInterval {
			s.lastPRCheck[watcherID] = now
			allowed = true
		}
		return nil
	})
	return allowed
}

func (s *Service) isPaused(ctx context.Context, projectID, threadID string) bool {
	if s.chat == nil {
		return false
	}
	return s.chat.IsThreadPaused(ctx, projectID, threadID)
}

func (s *Service) applyEval(ctx context.Context, w domain.Watcher, dec domain.EvalDecision, now time.Time, extra string, async bool) {
	switch dec.Action {
	case domain.EvalExpire:
		s.expireWatcher(w, now, dec.Detail)
	case domain.EvalHoldPaused:
		s.holdWatcher(w, now, dec.Detail)
	case domain.EvalFire:
		detail := dec.Detail
		if extra != "" {
			detail = detail + " — " + extra
		}
		s.fireWatcher(ctx, w, now, detail, async)
	}
}

func (s *Service) holdWatcher(w domain.Watcher, now time.Time, detail string) {
	var updated domain.Watcher
	changed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.watchers {
			if s.watchers[i].ID == w.ID && s.watchers[i].Status == domain.StatusActive {
				s.watchers[i].Status = domain.StatusWaitingResume
				s.watchers[i].StatusDetail = detail
				s.watchers[i].UpdatedAt = now
				updated = s.watchers[i]
				changed = true
				break
			}
		}
		return nil
	})
	if changed {
		s.persist()
		s.emit(EventWatcherUpdated, updated)
	}
}

func (s *Service) expireWatcher(w domain.Watcher, now time.Time, detail string) {
	var updated domain.Watcher
	changed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.watchers {
			if s.watchers[i].ID == w.ID && s.watchers[i].IsOpen() {
				s.watchers[i].Status = domain.StatusExpired
				s.watchers[i].StatusDetail = detail
				s.watchers[i].UpdatedAt = now
				updated = s.watchers[i]
				changed = true
				break
			}
		}
		delete(s.lastPRCheck, w.ID)
		return nil
	})
	if changed {
		s.persist()
		s.emit(EventWatcherExpired, updated)
	}
}

func (s *Service) fireWatcher(ctx context.Context, w domain.Watcher, now time.Time, detail string, async bool) {
	var triggered domain.Watcher
	claimed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		for i := range s.watchers {
			if s.watchers[i].ID == w.ID && s.watchers[i].IsOpen() {
				t := now
				s.watchers[i].Status = domain.StatusTriggered
				s.watchers[i].StatusDetail = detail
				s.watchers[i].TriggeredAt = &t
				s.watchers[i].UpdatedAt = now
				triggered = s.watchers[i]
				claimed = true
				break
			}
		}
		delete(s.lastPRCheck, w.ID)
		return nil
	})
	if !claimed {
		return
	}
	s.persist()
	s.emit(EventWatcherTriggered, triggered)

	if s.chat != nil {
		wakePrompt := fmt.Sprintf("[Watcher %s triggered: %s]\n%s", triggered.Kind, detail, triggered.Prompt)
		runWake := func(wakeCtx context.Context) {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("watcher wake panicked", "watcher_id", triggered.ID, "panic", r)
				}
			}()
			if err := s.chat.WakeBot(wakeCtx, triggered.ProjectID, triggered.ThreadID, triggered.TargetBotID, wakePrompt); err != nil {
				slog.Warn("watcher wake bot failed", "watcher_id", triggered.ID, "bot_id", triggered.TargetBotID, "error", err)
			}
		}
		if async {
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				wakeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
				defer cancel()
				runWake(wakeCtx)
			}()
		} else {
			runWake(ctx)
		}
	}
}

func (s *Service) pruneOldLocked() {
	if len(s.watchers) <= 128 {
		return
	}
	kept := make([]domain.Watcher, 0, 128)
	for _, w := range s.watchers {
		if w.IsOpen() {
			kept = append(kept, w)
		}
	}
	for i := len(s.watchers) - 1; i >= 0 && len(kept) < 128; i-- {
		if !s.watchers[i].IsOpen() {
			kept = append(kept, s.watchers[i])
		}
	}
	s.watchers = kept
}

func (s *Service) loadPersisted() {
	if s.dataDir == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(s.dataDir, watchersFileName))
	if err != nil {
		return
	}
	var saved []domain.Watcher
	if json.Unmarshal(data, &saved) == nil {
		s.watchers = saved
	}
}

func (s *Service) persist() {
	if s.dataDir == "" {
		return
	}
	var snap []domain.Watcher
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		snap = append([]domain.Watcher(nil), s.watchers...)
		return nil
	})
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		slog.Warn("create watchers data dir failed", "error", err)
		return
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		slog.Warn("marshal watchers state failed", "error", err)
		return
	}
	tmp, err := os.CreateTemp(s.dataDir, ".watchers-*.tmp")
	if err != nil {
		slog.Warn("create watchers temp file failed", "error", err)
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	_ = tmp.Chmod(0o600)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, filepath.Join(s.dataDir, watchersFileName)); err != nil {
		_ = os.Remove(tmpPath)
		slog.Warn("rename watchers state file failed", "error", err)
	}
}

func (s *Service) emit(kind string, w domain.Watcher) {
	if s.publishLive == nil {
		return
	}
	s.publishLive(kind, map[string]any{
		"id":            w.ID,
		"project_id":    w.ProjectID,
		"thread_id":     w.ThreadID,
		"kind":          string(w.Kind),
		"target_bot_id": w.TargetBotID,
		"pr_number":     w.PRNumber,
		"status":        string(w.Status),
		"detail":        w.StatusDetail,
		"prompt":        w.Prompt,
	})
}

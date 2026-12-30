package retention

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/storage/turso"
)

const (
	// EventRetentionUpdated is published when the retention policy changes.
	EventRetentionUpdated = "storage.retention_updated"
	// EventRetentionPurged is published after a scheduled or manual purge completes.
	EventRetentionPurged = "storage.retention_purged"

	defaultStartupDelay  = 30 * time.Second
	defaultPurgeInterval = 24 * time.Hour
)

// Store is the subset of turso.Store used by the retention service.
type Store interface {
	InspectStorageStats(ctx context.Context) (turso.StorageStats, error)
	RunRetentionPurge(ctx context.Context, policy turso.RetentionPolicy, now time.Time) (turso.PurgeResult, error)
}

// Config configures the storage retention service.
type Config struct {
	Store         Store
	StatePath     string
	StartupDelay  time.Duration
	PurgeInterval time.Duration
	PublishLive   func(kind string, payload any)
	Now           func() time.Time
}

// Snapshot is the read-model returned to Settings → Storage & Retention.
type Snapshot struct {
	Policy    turso.RetentionPolicy `json:"policy"`
	Defaults  turso.RetentionPolicy `json:"defaults"`
	Stats     turso.StorageStats    `json:"stats"`
	LastRun   *turso.PurgeResult    `json:"last_run,omitempty"`
	LastError string                `json:"last_error,omitempty"`
}

// PurgeResponse is returned by manual Purge & Compact requests.
type PurgeResponse struct {
	Result turso.PurgeResult  `json:"result"`
	Stats  turso.StorageStats `json:"stats"`
}

// Service manages Conduit's SQLite retention configuration, on-demand table
// size inspection, and periodic background purge/compaction.
type Service struct {
	store         Store
	statePath     string
	startupDelay  time.Duration
	purgeInterval time.Duration
	publishLive   func(kind string, payload any)
	now           func() time.Time

	mu        sync.Mutex
	purgeMu   sync.Mutex
	policy    turso.RetentionPolicy
	lastRun   *turso.PurgeResult
	lastError string

	loopMu     sync.Mutex
	loopCancel context.CancelFunc
	loopDone   chan struct{}
}

// NewService constructs a Service and loads persisted policy from StatePath
// (falling back to DefaultRetentionPolicy when absent or unreadable).
func NewService(cfg Config) *Service {
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	startupDelay := cfg.StartupDelay
	if startupDelay <= 0 {
		startupDelay = defaultStartupDelay
	}
	interval := cfg.PurgeInterval
	if interval <= 0 {
		interval = defaultPurgeInterval
	}
	svc := &Service{
		store:         cfg.Store,
		statePath:     cfg.StatePath,
		startupDelay:  startupDelay,
		purgeInterval: interval,
		publishLive:   cfg.PublishLive,
		now:           nowFn,
		policy:        turso.DefaultRetentionPolicy(),
	}
	svc.loadPersistedPolicy()
	return svc
}

// Policy returns a copy of the active retention policy.
func (s *Service) Policy() turso.RetentionPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy
}

// GetSnapshot returns the current policy, live table/DB sizes, and last purge info.
func (s *Service) GetSnapshot(ctx context.Context) (Snapshot, error) {
	if s.store == nil {
		return Snapshot{}, errors.New("retention store is not configured")
	}
	stats, err := s.store.InspectStorageStats(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	policy := s.policy
	var lastRun *turso.PurgeResult
	if s.lastRun != nil {
		cp := *s.lastRun
		lastRun = &cp
	}
	lastErr := s.lastError
	s.mu.Unlock()

	return Snapshot{
		Policy:    policy,
		Defaults:  turso.DefaultRetentionPolicy(),
		Stats:     stats,
		LastRun:   lastRun,
		LastError: lastErr,
	}, nil
}

// UpdatePolicy validates, persists, and applies a new retention policy.
func (s *Service) UpdatePolicy(ctx context.Context, next turso.RetentionPolicy) (Snapshot, error) {
	normalized := next.Normalize()
	if err := s.persistPolicy(normalized); err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	s.policy = normalized
	s.mu.Unlock()
	s.emit(EventRetentionUpdated, normalized)
	return s.GetSnapshot(ctx)
}

// RunPurgeNow executes one serialized retention purge immediately using the
// currently configured policy (even if automatic scheduled purge is paused).
func (s *Service) RunPurgeNow(ctx context.Context) (PurgeResponse, error) {
	if s.store == nil {
		return PurgeResponse{}, errors.New("retention store is not configured")
	}
	s.purgeMu.Lock()
	defer s.purgeMu.Unlock()

	policy := s.Policy()
	res, err := s.store.RunRetentionPurge(ctx, policy, s.now())
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return PurgeResponse{}, err
	}
	s.mu.Lock()
	cp := res
	s.lastRun = &cp
	s.lastError = ""
	s.mu.Unlock()

	stats, serr := s.store.InspectStorageStats(ctx)
	if serr != nil {
		return PurgeResponse{Result: res}, nil
	}
	s.emit(EventRetentionPurged, map[string]any{
		"result": res,
		"stats":  stats,
	})
	return PurgeResponse{Result: res, Stats: stats}, nil
}

// StartLoop launches the background daily retention scheduler.
func (s *Service) StartLoop() {
	s.loopMu.Lock()
	defer s.loopMu.Unlock()
	if s.loopCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.loopCancel = cancel
	s.loopDone = done

	go func() {
		defer close(done)
		timer := time.NewTimer(s.startupDelay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.runScheduledPass(ctx)
		}

		ticker := time.NewTicker(s.purgeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runScheduledPass(ctx)
			}
		}
	}()
}

// Close stops the background retention loop cleanly.
func (s *Service) Close() error {
	s.loopMu.Lock()
	cancel := s.loopCancel
	done := s.loopDone
	s.loopCancel = nil
	s.loopDone = nil
	s.loopMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	return nil
}

func (s *Service) runScheduledPass(ctx context.Context) {
	if !s.Policy().Enabled {
		return
	}
	passCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	resp, err := s.RunPurgeNow(passCtx)
	if err != nil {
		slog.Warn("scheduled storage retention purge failed", "error", err)
		return
	}
	if resp.Result.TotalAffected > 0 || resp.Result.BytesReclaimed > 0 {
		slog.Info("scheduled storage retention purge completed",
			"affected_rows", resp.Result.TotalAffected,
			"bytes_reclaimed", resp.Result.BytesReclaimed,
			"vacuum_ran", resp.Result.VacuumRan,
		)
	}
}

func (s *Service) loadPersistedPolicy() {
	if s.statePath == "" {
		return
	}
	data, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	// Start from defaults so newly added fields inherit sensible defaults.
	cfg := turso.DefaultRetentionPolicy()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return
	}
	s.policy = cfg.Normalize()
}

func (s *Service) persistPolicy(policy turso.RetentionPolicy) error {
	if s.statePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0o700); err != nil {
		return fmt.Errorf("create retention config dir: %w", err)
	}
	data, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal retention config: %w", err)
	}
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write retention config temp file: %w", err)
	}
	if err := os.Rename(tmp, s.statePath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit retention config: %w", err)
	}
	return nil
}

func (s *Service) emit(kind string, payload any) {
	if s.publishLive != nil {
		s.publishLive(kind, payload)
	}
}

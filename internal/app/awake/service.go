// Package awake implements Conduit's Keep Computer Awake ("Caffeine") service
// supporting On / Agent / Off modes, Keep screen on toggle, atomic config
// persistence, live agent/background-job activity tracking, and leak-free
// shutdown teardown (CON-26).
package awake

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MartinAndreev/conduit/internal/awakeinfra"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

// Mode controls when Conduit prevents the host machine from sleeping.
type Mode string

const (
	ModeOff   Mode = "off"
	ModeAgent Mode = "agent"
	ModeOn    Mode = "on"
)

// ErrInvalidMode reports an unsupported awake mode value.
var ErrInvalidMode = errors.New("invalid awake mode: expected off, agent, or on")

// ValidMode reports whether m is a valid Mode.
func ValidMode(m Mode) bool {
	return m == ModeOff || m == ModeAgent || m == ModeOn
}

// Config injects persistence path, OS inhibitor, and live event publishing.
type Config struct {
	StatePath   string
	Inhibitor   awakeinfra.Inhibitor
	PublishLive func(kind string, payload any)
	Now         func() time.Time
}

// UpdateRequest updates one or both awake settings.
type UpdateRequest struct {
	Mode         *Mode `json:"mode,omitempty"`
	KeepScreenOn *bool `json:"keep_screen_on,omitempty"`
}

// Status is the wire read model for GET/PUT /api/v1/system/awake and WS events.
type Status struct {
	Mode            Mode      `json:"mode"`
	KeepScreenOn    bool      `json:"keep_screen_on"`
	Active          bool      `json:"active"`
	ActiveWorkCount int       `json:"active_work_count"`
	StatusLabel     string    `json:"status_label"`
	Backend         string    `json:"backend"`
	Supported       bool      `json:"supported"`
	Error           string    `json:"error,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type persistedState struct {
	Mode         Mode `json:"mode"`
	KeepScreenOn bool `json:"keep_screen_on"`
}

// Service owns the Keep Computer Awake policy, persistence, and OS inhibitor lifecycle.
type Service struct {
	statePath   string
	inhibitor   awakeinfra.Inhibitor
	publishLive func(kind string, payload any)
	now         func() time.Time

	mu           sync.Mutex
	mode         Mode
	keepScreenOn bool
	activeWork   map[string]struct{}
	active       bool
	lastErr      string
	updatedAt    time.Time
	closed       bool
}

// NewService constructs the Keep Computer Awake service, restores persisted
// settings if present, and reconciles the OS sleep inhibitor immediately.
func NewService(cfg Config) *Service {
	inh := cfg.Inhibitor
	if inh == nil {
		inh = awakeinfra.NewPlatformInhibitor()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	s := &Service{
		statePath:   strings.TrimSpace(cfg.StatePath),
		inhibitor:   inh,
		publishLive: cfg.PublishLive,
		now:         nowFn,
		mode:        ModeOff,
		activeWork:  make(map[string]struct{}),
		updatedAt:   nowFn(),
	}
	s.loadPersisted()
	s.reconcileAndPublish(false)
	return s
}

// Status returns the current Keep Computer Awake read model.
func (s *Service) Status() Status {
	var st Status
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		st = s.snapshotLocked()
		return nil
	})
	return st
}

// Update changes mode and/or keep_screen_on, persists atomically, reconciles
// the OS sleep inhibitor, and broadcasts system.awake_updated.
func (s *Service) Update(req UpdateRequest) (Status, error) {
	if req.Mode != nil {
		normalized := Mode(strings.ToLower(strings.TrimSpace(string(*req.Mode))))
		if !ValidMode(normalized) {
			return Status{}, fmt.Errorf("%w: %q", ErrInvalidMode, *req.Mode)
		}
		req.Mode = &normalized
	}

	var toPersist persistedState
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if req.Mode != nil {
			s.mode = *req.Mode
		}
		if req.KeepScreenOn != nil {
			s.keepScreenOn = *req.KeepScreenOn
		}
		s.updatedAt = s.now()
		toPersist = persistedState{
			Mode:         s.mode,
			KeepScreenOn: s.keepScreenOn,
		}
		return nil
	})

	s.savePersisted(toPersist)
	return s.reconcileAndPublish(true), nil
}

// SetWorkActive marks one named unit of agent/background work (e.g. a bot turn
// or bulk cleanup job) as active or finished. In ModeAgent this automatically
// engages/releases the OS sleep inhibitor and broadcasts state transitions.
func (s *Service) SetWorkActive(key string, active bool) {
	k := strings.TrimSpace(key)
	if k == "" {
		return
	}
	changed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closed {
			return nil
		}
		_, existed := s.activeWork[k]
		if active && !existed {
			s.activeWork[k] = struct{}{}
			changed = true
		} else if !active && existed {
			delete(s.activeWork, k)
			changed = true
		}
		return nil
	})
	if changed {
		s.reconcileAndPublish(true)
	}
}

// ClearWorkPrefix removes all active work keys matching prefix (e.g. when a
// thread or global generation is stopped).
func (s *Service) ClearWorkPrefix(prefix string) {
	changed := false
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if s.closed {
			return nil
		}
		for k := range s.activeWork {
			if prefix == "" || strings.HasPrefix(k, prefix) {
				delete(s.activeWork, k)
				changed = true
			}
		}
		return nil
	})
	if changed {
		s.reconcileAndPublish(true)
	}
}

// Close releases any held OS sleep assertion cleanly during daemon shutdown.
func (s *Service) Close() error {
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.closed = true
		s.active = false
		return nil
	})
	if s.inhibitor != nil {
		return s.inhibitor.Close()
	}
	return nil
}

// DecideShouldInhibit is the deterministic policy rule deciding whether the OS
// sleep inhibitor should currently be engaged.
func DecideShouldInhibit(mode Mode, activeWorkCount int) bool {
	switch mode {
	case ModeOn:
		return true
	case ModeAgent:
		return activeWorkCount > 0
	default:
		return false
	}
}

func formatStatusLabel(mode Mode, active bool) string {
	switch mode {
	case ModeOn:
		if active {
			return "On · Active"
		}
		return "On · Inactive"
	case ModeAgent:
		if active {
			return "Agent · Active"
		}
		return "Agent · Idle"
	default:
		return "Off · Inactive"
	}
}

func (s *Service) reconcileAndPublish(publish bool) Status {
	var (
		wantActive  bool
		keepScreen  bool
		isClosed    bool
		prevActive  bool
		prevErr     string
	)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		isClosed = s.closed
		prevActive = s.active
		prevErr = s.lastErr
		wantActive = !isClosed && DecideShouldInhibit(s.mode, len(s.activeWork))
		keepScreen = wantActive && s.keepScreenOn
		return nil
	})
	if isClosed {
		return s.Status()
	}

	var applyErr error
	if s.inhibitor != nil {
		if wantActive && !s.inhibitor.Supported() {
			applyErr = fmt.Errorf("%s is not available on this host", s.inhibitor.BackendName())
			wantActive = false
		} else {
			applyErr = s.inhibitor.Apply(wantActive, keepScreen)
			if applyErr != nil {
				wantActive = false
			}
		}
	}

	var snap Status
	errStr := ""
	if applyErr != nil {
		errStr = applyErr.Error()
	}
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		s.active = wantActive
		s.lastErr = errStr
		if prevActive != wantActive || prevErr != errStr {
			s.updatedAt = s.now()
		}
		snap = s.snapshotLocked()
		return nil
	})

	if publish && s.publishLive != nil {
		s.publishLive("system.awake_updated", snap)
	}
	return snap
}

func (s *Service) snapshotLocked() Status {
	backend := "unsupported"
	supported := false
	if s.inhibitor != nil {
		backend = s.inhibitor.BackendName()
		supported = s.inhibitor.Supported()
	}
	return Status{
		Mode:            s.mode,
		KeepScreenOn:    s.keepScreenOn,
		Active:          s.active,
		ActiveWorkCount: len(s.activeWork),
		StatusLabel:     formatStatusLabel(s.mode, s.active),
		Backend:         backend,
		Supported:       supported,
		Error:           s.lastErr,
		UpdatedAt:       s.updatedAt,
	}
}

func (s *Service) loadPersisted() {
	if s.statePath == "" {
		return
	}
	raw, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var ps persistedState
	if err := json.Unmarshal(raw, &ps); err != nil {
		return
	}
	if ValidMode(ps.Mode) {
		s.mode = ps.Mode
	}
	s.keepScreenOn = ps.KeepScreenOn
}

func (s *Service) savePersisted(ps persistedState) {
	if s.statePath == "" {
		return
	}
	dir := filepath.Dir(s.statePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".awake-config-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Rename(tmpPath, s.statePath)
}

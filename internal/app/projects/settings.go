package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	domainchat "github.com/MartinAndreev/conduit/internal/chat"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/projects"
)

// SettingsStore persists per-project settings (display name, Git defaults, and
// external PM provider mappings) and the global group chat defaults atomically
// in a local JSON file under DataDir.
type SettingsStore struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	loaded  bool
	entries map[string]domain.ProjectSettings
	chat    domainchat.GroupChatDefaults
}

// NewSettingsStore creates a SettingsStore backed by path.
func NewSettingsStore(path string) *SettingsStore {
	return &SettingsStore{
		path:    strings.TrimSpace(path),
		now:     time.Now,
		entries: make(map[string]domain.ProjectSettings),
	}
}

type settingsFileEnvelope struct {
	Version  int                               `json:"version"`
	Projects map[string]domain.ProjectSettings `json:"projects"`
	Chat     *domainchat.GroupChatDefaults     `json:"chat_defaults,omitempty"`
}

func (s *SettingsStore) ensureLoadedLocked() error {
	if s.loaded {
		return nil
	}
	if s.entries == nil {
		s.entries = make(map[string]domain.ProjectSettings)
	}
	if s.path == "" {
		s.loaded = true
		return nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.loaded = true
			return nil
		}
		return fmt.Errorf("read project settings: %w", err)
	}
	var env settingsFileEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("decode project settings: %w", err)
	}
	for pid, cfg := range env.Projects {
		if strings.TrimSpace(cfg.ProjectID) == "" {
			cfg.ProjectID = pid
		}
		s.entries[pid] = domain.NormalizeProjectSettings(cfg)
	}
	if env.Chat != nil {
		s.chat = *env.Chat
	}
	s.loaded = true
	return nil
}

func (s *SettingsStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create project settings directory: %w", err)
	}
	env := settingsFileEnvelope{Version: 1, Projects: s.entries}
	if s.chat.DefaultAddressing != "" {
		env.Chat = &s.chat
	}
	encoded, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return fmt.Errorf("encode project settings: %w", err)
	}
	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o600); err != nil {
		return fmt.Errorf("write temp project settings: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("commit project settings: %w", err)
	}
	return nil
}

// ChatDefaults returns the global group chat defaults, all when never saved.
func (s *SettingsStore) ChatDefaults() (domainchat.GroupChatDefaults, error) {
	out := domainchat.GroupChatDefaults{DefaultAddressing: domainchat.DefaultAddressAll}
	if s == nil {
		return out, nil
	}
	err := lockscope.WithMutexLock(&s.mu, func() error {
		if err := s.ensureLoadedLocked(); err != nil {
			return err
		}
		if s.chat.DefaultAddressing != "" {
			out = s.chat
		}
		return nil
	})
	return out, err
}

// SetChatDefaults persists already validated global group chat defaults.
func (s *SettingsStore) SetChatDefaults(defaults domainchat.GroupChatDefaults) error {
	if s == nil {
		return errors.New("project settings store is nil")
	}
	return lockscope.WithMutexLock(&s.mu, func() error {
		if err := s.ensureLoadedLocked(); err != nil {
			return err
		}
		previous := s.chat
		s.chat = defaults
		if err := s.persistLocked(); err != nil {
			s.chat = previous
			return err
		}
		return nil
	})
}

// Get returns the persisted settings for projectID (or a default zero settings
// struct with ProjectID populated if none have been saved yet).
func (s *SettingsStore) Get(projectID string) domain.ProjectSettings {
	pid := strings.TrimSpace(projectID)
	if s == nil || pid == "" {
		return domain.ProjectSettings{ProjectID: pid}
	}
	var out domain.ProjectSettings
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		_ = s.ensureLoadedLocked()
		if cfg, ok := s.entries[pid]; ok {
			out = cfg
		} else {
			out = domain.ProjectSettings{ProjectID: pid}
		}
		return nil
	})
	return out
}

// GetAll returns a snapshot copy of all saved project settings keyed by project ID.
func (s *SettingsStore) GetAll() map[string]domain.ProjectSettings {
	if s == nil {
		return map[string]domain.ProjectSettings{}
	}
	var snapshot map[string]domain.ProjectSettings
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		_ = s.ensureLoadedLocked()
		snapshot = make(map[string]domain.ProjectSettings, len(s.entries))
		maps.Copy(snapshot, s.entries)
		return nil
	})
	return snapshot
}

// Upsert normalizes and atomically persists settings for a single project.
func (s *SettingsStore) Upsert(cfg domain.ProjectSettings) (domain.ProjectSettings, error) {
	if s == nil {
		return domain.ProjectSettings{}, errors.New("project settings store is nil")
	}
	norm := domain.NormalizeProjectSettings(cfg)
	if norm.ProjectID == "" {
		return domain.ProjectSettings{}, errors.New("project_id is required")
	}
	now := s.now().UTC()
	norm.UpdatedAt = &now

	var saved domain.ProjectSettings
	err := lockscope.WithMutexLock(&s.mu, func() error {
		if err := s.ensureLoadedLocked(); err != nil {
			return err
		}
		s.entries[norm.ProjectID] = norm
		saved = norm
		return s.persistLocked()
	})
	return saved, err
}

// AddAutoApproveRule appends a single normalized auto-approve rule to a
// project's settings without disturbing display name, git defaults, or PM mappings.
func (s *SettingsStore) AddAutoApproveRule(projectID string, rule domain.AutoApproveRule) (domain.ProjectSettings, error) {
	if s == nil {
		return domain.ProjectSettings{}, errors.New("project settings store is nil")
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return domain.ProjectSettings{}, errors.New("project_id is required")
	}
	normRules := domain.NormalizeAutoApproveRules([]domain.AutoApproveRule{rule})
	if len(normRules) == 0 {
		return domain.ProjectSettings{}, errors.New("invalid or overly broad auto-approve rule")
	}
	cur := s.Get(pid)
	cur.ProjectID = pid
	cur.AutoApproveRules = append(append([]domain.AutoApproveRule(nil), cur.AutoApproveRules...), normRules[0])
	return s.Upsert(cur)
}

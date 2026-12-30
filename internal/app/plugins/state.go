package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/MartinAndreev/conduit/internal/lockscope"
	domain "github.com/MartinAndreev/conduit/internal/plugins"
)

const stateVersion = 2

// pluginRecord is what Conduit remembers about one plugin. It never holds secrets.
type pluginRecord struct {
	Enabled  *bool                `json:"enabled,omitempty"`
	Approval *domain.Approval     `json:"approval,omitempty"`
	Origin   *domain.OriginRecord `json:"origin,omitempty"`
	// Next is written before an update moves the files, so that after a crash
	// the record fits both the old files and the new ones.
	Next *nextVersion `json:"next,omitempty"`
	// Waiting is an update that waits for the approval of a human.
	Waiting *domain.OriginRecord `json:"waiting,omitempty"`

	Connections []domain.Connection `json:"connections,omitempty"`
	// AgentStartsStopped: the user does not let the plugin start agents.
	AgentStartsStopped bool `json:"agent_starts_stopped,omitempty"`
	// AgentStarts are the times of the starts in the last hour.
	AgentStarts []time.Time `json:"agent_starts,omitempty"`
}

// nextVersion becomes true when its files are in place.
type nextVersion struct {
	Origin   domain.OriginRecord `json:"origin"`
	Approval *domain.Approval    `json:"approval,omitempty"`
}

type stateFile struct {
	Version int                     `json:"version"`
	Plugins map[string]pluginRecord `json:"plugins"`
}

// legacyRecord is the format before versions: trust without a content hash.
type legacyRecord struct {
	Enabled *bool `json:"enabled"`
	Trusted *bool `json:"trusted"`
}

func readState(path string) (map[string]pluginRecord, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]pluginRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	// "version" is also a valid plugin id, but its old record was an object.
	var version int
	if json.Unmarshal(fields["version"], &version) != nil {
		return readLegacyState(fields)
	}
	if version != stateVersion {
		return nil, fmt.Errorf("unknown version %d", version)
	}
	var state stateFile
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	if state.Plugins == nil {
		state.Plugins = map[string]pluginRecord{}
	}
	return state.Plugins, nil
}

// readLegacyState keeps the enabled choice of every plugin that was allowed to
// run. The old trust names no files, so it only becomes the reason to ask.
func readLegacyState(fields map[string]json.RawMessage) (map[string]pluginRecord, error) {
	out := make(map[string]pluginRecord, len(fields))
	for id, raw := range fields {
		var old legacyRecord
		if err := json.Unmarshal(raw, &old); err != nil {
			return nil, err
		}
		trusted := old.Trusted != nil && *old.Trusted
		record := pluginRecord{}
		if old.Enabled != nil {
			enabled := *old.Enabled && trusted
			record.Enabled = &enabled
		}
		if trusted {
			record.Approval = &domain.Approval{PluginID: id, Withdrawn: &domain.Withdrawal{Reason: domain.ReasonLegacyTrust}}
		}
		out[id] = record
	}
	return out, nil
}

func (s *Service) loadState() {
	if s.statePath == "" {
		return
	}
	records, err := readState(s.statePath)
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		if err != nil {
			s.stateUnreadable = true
			s.stateWarning = fmt.Sprintf("%s could not be read, so plugins need a new approval: %v", s.statePath, err)
			return nil
		}
		s.records = records
		return nil
	})
}

// saveState writes the current records. The snapshot is taken under saveMu, so
// an older one never replaces a newer one on disk.
func (s *Service) saveState() error {
	if s.statePath == "" {
		return nil
	}
	err := lockscope.WithMutexLock(&s.saveMu, func() error {
		var raw []byte
		var keepOld bool
		var revision uint64
		err := lockscope.WithMutexLock(&s.mu, func() error {
			keepOld, revision = s.stateUnreadable, s.connectionRevision
			var err error
			raw, err = json.MarshalIndent(stateFile{Version: stateVersion, Plugins: s.records}, "", "  ")
			return err
		})
		if err != nil {
			return err
		}
		if keepOld {
			if err := os.Rename(s.statePath, s.statePath+".unreadable"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if err := writeStateFile(s.statePath, raw); err != nil {
			return err
		}
		return lockscope.WithMutexLock(&s.mu, func() error {
			s.stateUnreadable, s.savedRevision = false, revision
			return nil
		})
	})
	if err != nil {
		return fmt.Errorf("save plugin state: %w", err)
	}
	return nil
}

// saveWithdrawals saves approvals that a check took away, and updates that it
// found in place. If that fails, the
// next check does the same again, so it is only worth a warning.
func (s *Service) saveWithdrawals() {
	var unsaved bool
	_ = lockscope.WithMutexLock(&s.mu, func() error {
		unsaved = s.unsaved
		s.unsaved = false
		return nil
	})
	if !unsaved {
		return
	}
	if err := s.saveState(); err != nil {
		_ = lockscope.WithMutexLock(&s.mu, func() error {
			s.unsaved = true
			s.warnings = append(s.warnings, err.Error())
			return nil
		})
	}
}

func writeStateFile(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plugins-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(raw)
	if err := errors.Join(writeErr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

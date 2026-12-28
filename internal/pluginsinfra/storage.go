package pluginsinfra

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"

	"github.com/MartinAndreev/conduit/internal/lockscope"
)

const (
	maxStorageKeyBytes   = 128
	maxStorageValueBytes = 256 << 10
	maxStorageKeys       = 1000
	maxStorageBytes      = 5 << 20
)

// ErrStorageLimit reports a key, a value or a plugin that is over its limit.
var ErrStorageLimit = errors.New("plugin storage limit")

// PluginStorage keeps small JSON values for each plugin, one file per plugin.
type PluginStorage struct {
	dir string
	mu  sync.Mutex
}

func NewPluginStorage(dir string) *PluginStorage { return &PluginStorage{dir: dir} }

func (s *PluginStorage) file(pluginID string) string {
	return filepath.Join(s.dir, "storage-"+url.PathEscape(pluginID)+".json")
}

// Get returns a stored value, or null.
func (s *PluginStorage) Get(pluginID, key string) (json.RawMessage, error) {
	if err := checkStorageKey(key); err != nil {
		return nil, err
	}
	value := json.RawMessage("null")
	err := lockscope.WithMutexLock(&s.mu, func() error {
		values, err := s.read(pluginID)
		if stored, ok := values[key]; ok {
			value = stored
		}
		return err
	})
	return value, err
}

// Set stores a JSON value. null deletes the key.
func (s *PluginStorage) Set(pluginID, key string, value json.RawMessage) error {
	if err := checkStorageKey(key); err != nil {
		return err
	}
	if len(value) > maxStorageValueBytes {
		return fmt.Errorf("%w: a value is over %d bytes", ErrStorageLimit, maxStorageValueBytes)
	}
	return lockscope.WithMutexLock(&s.mu, func() error {
		values, err := s.read(pluginID)
		if err != nil {
			return err
		}
		if trimmed := bytes.TrimSpace(value); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			if _, ok := values[key]; !ok {
				return nil
			}
			delete(values, key)
		} else {
			values[key] = value
		}
		if len(values) > maxStorageKeys {
			return fmt.Errorf("%w: more than %d keys", ErrStorageLimit, maxStorageKeys)
		}
		raw, err := json.Marshal(values)
		if err != nil {
			return err
		}
		if len(raw) > maxStorageBytes {
			return fmt.Errorf("%w: more than %d bytes in total", ErrStorageLimit, maxStorageBytes)
		}
		return s.write(pluginID, raw)
	})
}

// Remove deletes everything a plugin stored. The uninstaller calls it.
func (s *PluginStorage) Remove(pluginID string) error {
	return lockscope.WithMutexLock(&s.mu, func() error {
		if err := os.Remove(s.file(pluginID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove plugin storage: %w", err)
		}
		return nil
	})
}

func (s *PluginStorage) read(pluginID string) (map[string]json.RawMessage, error) {
	values := map[string]json.RawMessage{}
	raw, err := os.ReadFile(s.file(pluginID))
	if errors.Is(err, os.ErrNotExist) {
		return values, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read plugin storage: %w", pathless(err))
	}
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, errors.New("the storage of the plugin is damaged")
	}
	return values, nil
}

func (s *PluginStorage) write(pluginID string, raw []byte) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("write plugin storage: %w", pathless(err))
	}
	tmp, err := os.CreateTemp(s.dir, ".storage-*")
	if err != nil {
		return fmt.Errorf("write plugin storage: %w", pathless(err))
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(raw)
	if err := errors.Join(writeErr, tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write plugin storage: %w", pathless(err))
	}
	if err := os.Rename(tmp.Name(), s.file(pluginID)); err != nil {
		return fmt.Errorf("write plugin storage: %w", pathless(err))
	}
	return nil
}

func checkStorageKey(key string) error {
	if key == "" || len(key) > maxStorageKeyBytes || !utf8.ValidString(key) {
		return fmt.Errorf("%w: a key has 1 to %d bytes", ErrStorageLimit, maxStorageKeyBytes)
	}
	return nil
}

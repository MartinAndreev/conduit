package credentialsinfra

import (
	"context"
	"sync"

	"github.com/MartinAndreev/conduit/internal/credentials"
	"github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
)

type memoryRecord struct {
	account string
	secret  string
}

// MemoryStore is an in-memory credential store for deterministic tests and
// sandboxes where the host OS Keychain should not be mutated.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]memoryRecord
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: make(map[string]memoryRecord)}
}

func (m *MemoryStore) BackendName() string {
	return "In-Memory Test Keychain"
}

func (m *MemoryStore) Get(_ context.Context, provider string) (string, string, error) {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return "", "", err
	}
	var rec memoryRecord
	var ok bool
	_ = lockscope.WithMutexLock(&m.mu, func() error {
		rec, ok = m.records[id]
		return nil
	})
	if !ok {
		return "", "", credentials.ErrNotFound
	}
	return rec.account, rec.secret, nil
}

func (m *MemoryStore) Set(_ context.Context, provider string, account string, secret string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	if err := rules.ValidateSecret(secret); err != nil {
		return err
	}
	return lockscope.WithMutexLock(&m.mu, func() error {
		m.records[id] = memoryRecord{account: account, secret: secret}
		return nil
	})
}

func (m *MemoryStore) Delete(_ context.Context, provider string) error {
	id, err := rules.NormalizeProviderID(provider)
	if err != nil {
		return err
	}
	return lockscope.WithMutexLock(&m.mu, func() error {
		if _, ok := m.records[id]; !ok {
			return credentials.ErrNotFound
		}
		delete(m.records, id)
		return nil
	})
}

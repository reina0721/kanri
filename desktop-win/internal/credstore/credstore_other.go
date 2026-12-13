//go:build !windows

package credstore

import "sync"

// MemoryStore is a non-Windows fallback and test double.
type MemoryStore struct {
	mu     sync.RWMutex
	tokens map[string]string
}

func New() Store {
	return NewMemory()
}

func NewMemory() *MemoryStore {
	return &MemoryStore{tokens: make(map[string]string)}
}

func (m *MemoryStore) SaveToken(accountKey, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[accountKey] = token
	return nil
}

func (m *MemoryStore) LoadToken(accountKey string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.tokens[accountKey]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (m *MemoryStore) DeleteToken(accountKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, accountKey)
	return nil
}

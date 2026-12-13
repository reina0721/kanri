package credstore

import "sync"

// InMemoryStore provides an isolated in-memory credential store for unit & integration tests on all platforms.
type InMemoryStore struct {
	mu     sync.RWMutex
	tokens map[string]string
}

func NewInMemory() *InMemoryStore {
	return &InMemoryStore{tokens: make(map[string]string)}
}

func (m *InMemoryStore) SaveToken(accountKey, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[accountKey] = token
	return nil
}

func (m *InMemoryStore) LoadToken(accountKey string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.tokens[accountKey]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (m *InMemoryStore) DeleteToken(accountKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, accountKey)
	return nil
}

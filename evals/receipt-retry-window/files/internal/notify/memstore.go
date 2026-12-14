package notify

import (
	"context"
	"sync"
	"time"
)

// MemStore is a Store in memory, for tests. Production uses the same
// semantics in Redis with AOF persistence.
type MemStore struct {
	mu     sync.Mutex
	Now    func() time.Time
	claims map[string]time.Time // key → lease end
	done   map[string]string    // key → provider message ID
}

// NewMemStore returns an empty store on the real clock.
func NewMemStore() *MemStore {
	return &MemStore{Now: time.Now, claims: map[string]time.Time{}, done: map[string]string{}}
}

func (m *MemStore) Claim(_ context.Context, key string, lease time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.done[key]; ok {
		return true, nil
	}
	if end, ok := m.claims[key]; ok && m.Now().Before(end) {
		return false, ErrInProgress
	}
	m.claims[key] = m.Now().Add(lease)
	return false, nil
}

func (m *MemStore) Complete(_ context.Context, key, ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.done[key] = ref
	delete(m.claims, key)
	return nil
}

func (m *MemStore) Release(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.claims, key)
	return nil
}

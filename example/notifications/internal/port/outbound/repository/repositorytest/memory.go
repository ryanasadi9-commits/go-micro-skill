package repositorytest

import (
	"context"
	"sync"
	"time"

	"github.com/yourorg/notifications/internal/domain"
	"github.com/yourorg/notifications/internal/port/outbound/repository"
)

// Memory ends claims when their lease runs out, as the NATS adapter does;
// records and first sends last as long as the Memory does.
type Memory struct {
	mu       sync.Mutex
	revision uint64
	entries  map[string]entry
	first    map[string]repository.Attempt
}

var _ repository.DeliveryRepository = (*Memory)(nil)

// entry is a claim in force until expires, or a record once sent.
type entry struct {
	revision    uint64
	expires     time.Time
	sent        bool
	providerRef string
}

func NewMemory() *Memory {
	return &Memory{entries: map[string]entry{}, first: map[string]repository.Attempt{}}
}

func (m *Memory) Claim(
	_ context.Context,
	key string,
	lease time.Duration,
	attempt repository.Attempt,
) (repository.Claim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.current(key); ok {
		if e.sent {
			return repository.Claim{}, domain.ErrAlreadyDelivered
		}
		return repository.Claim{}, domain.ErrDeliveryInProgress
	}
	m.revision++
	m.entries[key] = entry{revision: m.revision, expires: time.Now().Add(lease)}
	if _, ok := m.first[key]; !ok {
		m.first[key] = attempt
	}
	return repository.Claim{Key: key, Revision: m.revision, First: m.first[key]}, nil
}

func (m *Memory) Complete(_ context.Context, c repository.Claim, providerRef string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.current(c.Key)
	if !ok || e.sent || e.revision != c.Revision {
		return domain.ErrClaimLost
	}
	m.revision++
	m.entries[c.Key] = entry{revision: m.revision, sent: true, providerRef: providerRef}
	return nil
}

func (m *Memory) Release(_ context.Context, c repository.Claim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.current(c.Key); ok && !e.sent && e.revision == c.Revision {
		delete(m.entries, c.Key)
	}
	return nil
}

func (m *Memory) Claimed(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.current(key)
	return ok && !e.sent
}

func (m *Memory) ProviderRef(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.current(key)
	return e.providerRef, ok && e.sent
}

// ForgetFirstSend does what an operator does once the provider confirms that no
// message went out.
func (m *Memory) ForgetFirstSend(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.first, key)
}

func (m *Memory) EndLeases() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, e := range m.entries {
		if !e.sent {
			delete(m.entries, key)
		}
	}
}

// current drops a claim whose lease ran out. The caller holds m.mu.
func (m *Memory) current(key string) (entry, bool) {
	e, ok := m.entries[key]
	if ok && !e.sent && !time.Now().Before(e.expires) {
		delete(m.entries, key)
		return entry{}, false
	}
	return e, ok
}

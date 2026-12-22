package repositorytest

import (
	"context"
	"errors"
	"sync"

	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
)

// Memory passes the same contract suite as the PostgreSQL adapter, so tests that
// use it rely only on what the real store does. One lock serializes every call,
// as row locks serialize the writes to one key.
type Memory struct {
	mu     sync.Mutex
	orders map[orderKey]*domain.Order
	keys   map[claimKey]record
}

type orderKey struct{ tenantID, orderID string }

type claimKey struct{ tenantID, scoped string }

type record struct {
	fingerprint string
	outcome     repository.OrderOutcome
}

var _ repository.OrderRepository = (*Memory)(nil)

func NewMemory() *Memory {
	return &Memory{orders: map[orderKey]*domain.Order{}, keys: map[claimKey]record{}}
}

func (m *Memory) PlaceOrder(_ context.Context, tenantID string, key repository.IdempotencyKey,
	create func() (*domain.Order, error)) (repository.OrderOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if out, found, err := m.replay(tenantID, key); found {
		return out, err
	}
	o, err := create()
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	if o.TenantID() != tenantID {
		return repository.OrderOutcome{}, errors.New("place order: the order and its key belong to different tenants")
	}
	if _, taken := m.orders[orderKey{tenantID, o.ID()}]; taken {
		return repository.OrderOutcome{}, errors.New("place order: the order ID is taken")
	}
	return m.save(tenantID, key, o)
}

func (m *Memory) UpdateOrder(_ context.Context, key repository.IdempotencyKey, ref repository.OrderRef,
	update func(*domain.Order) error) (repository.OrderOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if out, found, err := m.replay(ref.TenantID, key); found {
		return out, err
	}
	o, err := m.find(ref)
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	if err := update(o); err != nil {
		return repository.OrderOutcome{}, err
	}
	return m.save(ref.TenantID, key, o)
}

func (m *Memory) GetOrder(_ context.Context, ref repository.OrderRef) (*domain.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.find(ref)
}

func (m *Memory) replay(
	tenantID string,
	key repository.IdempotencyKey,
) (_ repository.OrderOutcome, found bool, _ error) {
	r, ok := m.keys[claimKey{tenantID, key.Scoped}]
	switch {
	case !ok:
		return repository.OrderOutcome{}, false, nil
	case r.fingerprint != key.Fingerprint:
		return repository.OrderOutcome{}, true, domain.ErrIdempotencyKeyReused
	}
	return r.outcome, true, nil
}

// find returns a copy of the order, so a caller's changes reach the store
// only through save.
func (m *Memory) find(ref repository.OrderRef) (*domain.Order, error) {
	o, ok := m.orders[orderKey{ref.TenantID, ref.OrderID}]
	if !ok || o.CustomerID() != ref.CustomerID {
		return nil, domain.ErrOrderNotFound
	}
	return clone(o)
}

// save stores o and records its outcome under key, as one step.
func (m *Memory) save(
	tenantID string,
	key repository.IdempotencyKey,
	o *domain.Order,
) (repository.OrderOutcome, error) {
	stored, err := clone(o)
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	m.orders[orderKey{tenantID, o.ID()}] = stored
	out := repository.OrderOutcome{OrderID: o.ID(), Status: o.Status()}
	m.keys[claimKey{tenantID, key.Scoped}] = record{fingerprint: key.Fingerprint, outcome: out}
	return out, nil
}

func clone(o *domain.Order) (*domain.Order, error) {
	return domain.RestoreOrder(
		o.ID(),
		domain.Owner{TenantID: o.TenantID(), CustomerID: o.CustomerID()},
		o.Status(),
		o.Items(),
	)
}

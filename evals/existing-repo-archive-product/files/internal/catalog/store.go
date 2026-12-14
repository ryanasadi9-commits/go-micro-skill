package catalog

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// Store keeps each tenant's products in memory. It is safe for concurrent
// use.
type Store struct {
	mu       sync.Mutex
	now      func() time.Time
	products map[string]map[string]Product // tenant → product ID → product
}

// NewStore returns an empty store that stamps times with now.
func NewStore(now func() time.Time) *Store {
	return &Store{now: now, products: map[string]map[string]Product{}}
}

// Create adds a product. It fails with ErrConflict if the ID is taken.
func (s *Store) Create(tenant string, p Product) (Product, error) {
	if err := p.Validate(); err != nil {
		return Product{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.products[tenant][p.ID]; ok {
		return Product{}, ErrConflict
	}
	if s.products[tenant] == nil {
		s.products[tenant] = map[string]Product{}
	}
	p.CreatedAt = s.now().UTC()
	p.UpdatedAt = p.CreatedAt
	s.products[tenant][p.ID] = p
	return p, nil
}

// Get returns one product.
func (s *Store) Get(tenant, id string) (Product, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.products[tenant][id]
	if !ok {
		return Product{}, ErrNotFound
	}
	return p, nil
}

// List returns the tenant's products, ordered by ID.
func (s *Store) List(tenant string) []Product {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]Product, 0, len(s.products[tenant]))
	for _, p := range s.products[tenant] {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b Product) int { return strings.Compare(a.ID, b.ID) })
	return list
}

// UpdatePrice changes a product's price.
func (s *Store) UpdatePrice(tenant, id string, priceCents int64) (Product, error) {
	if err := validPrice(priceCents); err != nil {
		return Product{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.products[tenant][id]
	if !ok {
		return Product{}, ErrNotFound
	}
	p.PriceCents = priceCents
	p.UpdatedAt = s.now().UTC()
	s.products[tenant][id] = p
	return p, nil
}

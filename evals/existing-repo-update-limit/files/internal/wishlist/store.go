package wishlist

import "sync"

// Store keeps each tenant's wishlists in memory. It is safe for concurrent
// use.
type Store struct {
	mu        sync.Mutex
	wishlists map[string]map[string]*Wishlist // tenant → wishlist ID → wishlist
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{wishlists: map[string]map[string]*Wishlist{}}
}

// Get returns a copy of the tenant's wishlist, or ErrNotFound.
func (s *Store) Get(tenant, id string) (Wishlist, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.wishlists[tenant][id]
	if !ok {
		return Wishlist{}, ErrNotFound
	}
	return Wishlist{ID: w.ID, Items: append([]Item(nil), w.Items...)}, nil
}

// AddItem adds item to the tenant's wishlist, creating the wishlist on its
// first item, and returns the wishlist as it is afterwards.
func (s *Store) AddItem(tenant, id string, item Item) (Wishlist, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wishlists[tenant] == nil {
		s.wishlists[tenant] = map[string]*Wishlist{}
	}
	w, ok := s.wishlists[tenant][id]
	if !ok {
		w = &Wishlist{ID: id}
	}
	if err := w.Add(item); err != nil {
		return Wishlist{}, err
	}
	s.wishlists[tenant][id] = w
	return Wishlist{ID: w.ID, Items: append([]Item(nil), w.Items...)}, nil
}

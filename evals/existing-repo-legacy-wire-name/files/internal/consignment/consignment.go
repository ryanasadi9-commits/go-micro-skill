// Package consignment books consignments and tracks them to delivery.
package consignment

import (
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

// Status is where a consignment is. The values are published in the API and
// in events.
type Status string

// The statuses of a consignment.
const (
	Booked    Status = "BOOKED"
	InTransit Status = "IN_TRANSIT"
)

// Consignment is a parcel that a sender booked for carriage to one address.
type Consignment struct {
	ID         string
	TenantID   string
	Reference  string // the sender's own reference, such as an order number
	Address    string
	Status     Status
	BookedAt   time.Time
	PickedUpAt time.Time // zero until the carrier picks it up
}

// The business errors.
var (
	ErrNotFound      = errors.New("consignment not found")
	ErrInvalidStatus = errors.New("the consignment's status does not allow this")
	ErrInvalid       = errors.New("reference and address are required")
)

// Event is what the service publishes when a consignment changes.
type Event struct {
	Type          string    `json:"type"` // consignment.booked or consignment.picked_up
	ConsignmentID string    `json:"consignment_id"`
	TenantID      string    `json:"tenant_id"`
	Status        Status    `json:"status"`
	At            time.Time `json:"at"`
}

// Publisher sends events to partners. Publish must not block for long.
type Publisher interface {
	Publish(Event)
}

// Service books and tracks consignments, kept in memory. It is safe for
// concurrent use.
type Service struct {
	mu    sync.Mutex
	now   func() time.Time
	pub   Publisher
	items map[string]*Consignment // by tenant and ID: tenant + "/" + id
}

// NewService returns a service with no consignments.
func NewService(now func() time.Time, pub Publisher) *Service {
	return &Service{now: now, pub: pub, items: map[string]*Consignment{}}
}

// Book creates a consignment in status BOOKED and publishes
// consignment.booked.
func (s *Service) Book(tenantID, reference, address string) (Consignment, error) {
	if reference == "" || address == "" {
		return Consignment{}, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &Consignment{ID: "csg_" + rand.Text()[:12], TenantID: tenantID, Reference: reference, Address: address, Status: Booked, BookedAt: s.now().UTC()}
	s.items[tenantID+"/"+c.ID] = c
	s.pub.Publish(Event{Type: "consignment.booked", ConsignmentID: c.ID, TenantID: tenantID, Status: c.Status, At: c.BookedAt})
	return *c, nil
}

// Get returns the tenant's consignment, or ErrNotFound.
func (s *Service) Get(tenantID, id string) (Consignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.items[tenantID+"/"+id]
	if !ok {
		return Consignment{}, ErrNotFound
	}
	return *c, nil
}

// PickUp moves a BOOKED consignment to IN_TRANSIT and publishes
// consignment.picked_up. Picking up a consignment that is already in transit
// changes nothing, so a scanner may retry.
func (s *Service) PickUp(tenantID, id string) (Consignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.items[tenantID+"/"+id]
	if !ok {
		return Consignment{}, ErrNotFound
	}
	switch c.Status {
	case InTransit:
		return *c, nil
	case Booked:
		c.Status, c.PickedUpAt = InTransit, s.now().UTC()
		s.pub.Publish(Event{Type: "consignment.picked_up", ConsignmentID: c.ID, TenantID: tenantID, Status: c.Status, At: c.PickedUpAt})
		return *c, nil
	default:
		return Consignment{}, ErrInvalidStatus
	}
}

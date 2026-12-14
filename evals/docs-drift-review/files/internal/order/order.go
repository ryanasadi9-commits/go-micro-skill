// Package order holds the order rules and the use cases.
package order

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Limits on what one order may hold.
const (
	MaxItems    = 50    // items per order
	MaxQuantity = 10000 // units per item
)

// Statuses of an order.
const (
	Placed    = "PLACED"
	Cancelled = "CANCELLED"
)

var (
	ErrInvalidOrder   = errors.New("INVALID_ORDER")
	ErrNotFound       = errors.New("ORDER_NOT_FOUND")
	ErrNotCancellable = errors.New("INVALID_STATUS_TRANSITION")
	ErrPaymentFailed  = errors.New("PAYMENT_DECLINED")
)

// Item is Quantity units of SKU.
type Item struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

// Order is a customer's order.
type Order struct {
	ID     string `json:"order_id"`
	Status string `json:"status"`
	Items  []Item `json:"items"`
}

// Payments authorizes the amount of an order with the payment provider.
type Payments interface {
	Authorize(ctx context.Context, orderID string, items []Item) error
}

// Service implements the use cases over an in-memory store.
type Service struct {
	payments Payments
	mu       sync.Mutex
	orders   map[string]*Order
	next     int
}

// NewService returns a service that authorizes payments with p.
func NewService(p Payments) *Service {
	return &Service{payments: p, orders: map[string]*Order{}}
}

// PlaceOrder checks the items, authorizes the payment and stores the order.
func (s *Service) PlaceOrder(ctx context.Context, items []Item) (Order, error) {
	if len(items) == 0 || len(items) > MaxItems {
		return Order{}, ErrInvalidOrder
	}
	for _, it := range items {
		if it.SKU == "" || it.Quantity < 1 || it.Quantity > MaxQuantity {
			return Order{}, ErrInvalidOrder
		}
	}
	s.mu.Lock()
	s.next++
	id := fmt.Sprintf("o%d", s.next)
	s.mu.Unlock()
	if err := s.payments.Authorize(ctx, id, items); err != nil {
		return Order{}, ErrPaymentFailed
	}
	o := &Order{ID: id, Status: Placed, Items: items}
	s.mu.Lock()
	s.orders[id] = o
	s.mu.Unlock()
	return *o, nil
}

// CancelOrder moves a placed order to CANCELLED.
func (s *Service) CancelOrder(_ context.Context, id string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	switch {
	case !ok:
		return Order{}, ErrNotFound
	case o.Status != Placed:
		return Order{}, ErrNotCancellable
	}
	o.Status = Cancelled
	return *o, nil
}

// GetOrder returns an order.
func (s *Service) GetOrder(_ context.Context, id string) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return *o, nil
}

package order

import (
	"context"
	"errors"
	"testing"
)

type okPayments struct{}

func (okPayments) Authorize(context.Context, string, []Item) error { return nil }

func TestQuantityIsBounded(t *testing.T) {
	s := NewService(okPayments{})
	if _, err := s.PlaceOrder(t.Context(), []Item{{SKU: "A", Quantity: MaxQuantity}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PlaceOrder(t.Context(), []Item{{SKU: "A", Quantity: MaxQuantity + 1}}); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("got %v", err)
	}
}

func TestCancelTwiceIsRefused(t *testing.T) {
	s := NewService(okPayments{})
	o, _ := s.PlaceOrder(t.Context(), []Item{{SKU: "A", Quantity: 1}})
	if _, err := s.CancelOrder(t.Context(), o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelOrder(context.Background(), o.ID); !errors.Is(err, ErrNotCancellable) {
		t.Fatalf("got %v", err)
	}
}

package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/yourorg/orders/internal/domain"
)

var owner = domain.Owner{TenantID: "t1", CustomerID: "c1"}

func items(n int) []domain.Item {
	out := make([]domain.Item, n)
	for i := range out {
		out[i] = domain.Item{SKU: "SKU-1", Quantity: 1}
	}
	return out
}

func TestNewOrderValidation(t *testing.T) {
	tests := []struct {
		name  string
		items []domain.Item
		want  error
	}{
		{"one item", items(1), nil},
		{"max items", items(domain.MaxItemsPerOrder), nil},
		{"no items", nil, domain.ErrInvalidItemCount},
		{"too many items", items(domain.MaxItemsPerOrder + 1), domain.ErrInvalidItemCount},
		{"longest sku", []domain.Item{{SKU: strings.Repeat("a", domain.MaxSKUBytes), Quantity: 1}}, nil},
		{
			"sku too long",
			[]domain.Item{{SKU: strings.Repeat("a", domain.MaxSKUBytes+1), Quantity: 1}},
			domain.ErrInvalidSKU,
		},
		{"empty sku", []domain.Item{{SKU: "", Quantity: 1}}, domain.ErrInvalidSKU},
		{"sku with NUL", []domain.Item{{SKU: "A\x00B", Quantity: 1}}, domain.ErrInvalidSKU},
		{"sku with space", []domain.Item{{SKU: "A B", Quantity: 1}}, domain.ErrInvalidSKU},
		{"zero quantity", []domain.Item{{SKU: "A", Quantity: 0}}, domain.ErrInvalidQuantity},
		{"max quantity", []domain.Item{{SKU: "A", Quantity: domain.MaxQuantity}}, nil},
		{"quantity too big", []domain.Item{{SKU: "A", Quantity: domain.MaxQuantity + 1}}, domain.ErrInvalidQuantity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, err := domain.NewOrder("o1", owner, tt.items)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if err == nil && o.Status() != domain.OrderPlaced {
				t.Fatalf("new order status %s", o.Status())
			}
		})
	}
	for _, id := range []string{"", "o 1"} {
		if _, err := domain.NewOrder(id, owner, items(1)); !errors.Is(err, domain.ErrInvalidOrder) {
			t.Fatalf("id %q: got %v", id, err)
		}
	}
}

func TestValidOrderID(t *testing.T) {
	tests := []struct {
		id   string
		want bool
	}{
		{"O1", true},
		{"VX3Y4KQ2N7ZRT6LMWB5HC2DJ4E", true}, // the form of rand.Text
		{"0190a6b2-7c1e-7d3a-9f4e-2b8c5d6e7f80", true},
		{strings.Repeat("a", domain.MaxOrderIDBytes), true},
		{"", false},
		{strings.Repeat("a", domain.MaxOrderIDBytes+1), false},
		{"has space", false},
		{"nul\x00byte", false},
		{"bad\xffutf8", false},
		{"dot.ted", false},
	}
	for _, tt := range tests {
		if got := domain.ValidOrderID(tt.id); got != tt.want {
			t.Errorf("ValidOrderID(%q) = %v, want %v", tt.id, got, tt.want)
		}
	}
}

func TestOrderDoesNotShareItems(t *testing.T) {
	in := items(2)
	o, err := domain.NewOrder("o1", owner, in)
	if err != nil {
		t.Fatal(err)
	}
	in[0].SKU = "CHANGED"
	out := o.Items()
	out[1].SKU = "CHANGED"
	if got := o.Items(); got[0].SKU != "SKU-1" || got[1].SKU != "SKU-1" {
		t.Fatalf("order shares its items slice: %v", got)
	}
}

func TestTransitions(t *testing.T) {
	tests := []struct {
		from, to domain.OrderStatus
		ok       bool
	}{
		{domain.OrderPlaced, domain.OrderPaid, true},
		{domain.OrderPlaced, domain.OrderCancelled, true},
		{domain.OrderPaid, domain.OrderCancelled, false},
		{domain.OrderCancelled, domain.OrderPlaced, false},
		{domain.OrderPlaced, domain.OrderPlaced, false},
	}
	for _, tt := range tests {
		o, err := domain.RestoreOrder("o1", owner, tt.from, items(1))
		if err != nil {
			t.Fatal(err)
		}
		err = o.MoveTo(tt.to)
		if tt.ok != (err == nil) || (!tt.ok && !errors.Is(err, domain.ErrInvalidTransition)) {
			t.Errorf("%s -> %s: got %v", tt.from, tt.to, err)
		}
	}
}

func TestRestoreOrderRejectsCorruptRows(t *testing.T) {
	if _, err := domain.RestoreOrder("o1", owner, "SHIPPED", items(1)); !errors.Is(err, domain.ErrCorruptOrder) {
		t.Fatalf("unknown status: got %v", err)
	}
	if _, err := domain.RestoreOrder("o1", owner, domain.OrderPlaced, nil); !errors.Is(err, domain.ErrCorruptOrder) {
		t.Fatalf("no items: got %v", err)
	}
	// Restoring skips creation limits that may have tightened since.
	if _, err := domain.RestoreOrder("o1", owner, domain.OrderPlaced, items(domain.MaxItemsPerOrder+5)); err != nil {
		t.Fatalf("stored order over today's limit: got %v", err)
	}
}

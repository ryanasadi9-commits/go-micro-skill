package domain

import "slices"

// OrderStatus is where an order is in its lifecycle. The values are stored
// in the database as they are, so never rename one.
type OrderStatus string

const (
	OrderPlaced    OrderStatus = "PLACED"
	OrderPaid      OrderStatus = "PAID"
	OrderCancelled OrderStatus = "CANCELLED"
)

func (s OrderStatus) Valid() bool {
	switch s {
	case OrderPlaced, OrderPaid, OrderCancelled:
		return true
	}
	return false
}

func (s OrderStatus) CanMoveTo(next OrderStatus) bool {
	return s == OrderPlaced && (next == OrderPaid || next == OrderCancelled)
}

type Item struct {
	SKU      string
	Quantity int32
}

// Order is a customer's order. Its fields are private, so every change goes
// through a method that keeps the invariants.
type Order struct {
	id         string
	tenantID   string
	customerID string
	status     OrderStatus
	items      []Item
}

type Owner struct {
	TenantID   string
	CustomerID string
}

// NewOrder checks a new order against the current business rules. It fails
// with ErrInvalidItemCount, ErrInvalidSKU or ErrInvalidQuantity for bad
// input, and with ErrInvalidOrder, an internal error, for a malformed ID or a
// missing owner.
func NewOrder(id string, owner Owner, items []Item) (*Order, error) {
	if !ValidOrderID(id) || owner.TenantID == "" || owner.CustomerID == "" {
		return nil, ErrInvalidOrder
	}
	if len(items) == 0 || len(items) > MaxItemsPerOrder {
		return nil, ErrInvalidItemCount
	}
	for _, it := range items {
		if !validSKU(it.SKU) {
			return nil, ErrInvalidSKU
		}
		if it.Quantity < 1 || it.Quantity > MaxQuantity {
			return nil, ErrInvalidQuantity
		}
	}
	return &Order{
		id: id, tenantID: owner.TenantID, customerID: owner.CustomerID,
		status: OrderPlaced, items: slices.Clone(items),
	}, nil
}

// RestoreOrder rebuilds an order read from storage. It checks structural
// invariants only, because creation limits may have changed since the order
// was stored. Bad data fails with ErrCorruptOrder, an internal error.
func RestoreOrder(id string, owner Owner, status OrderStatus, items []Item) (*Order, error) {
	if id == "" || owner.TenantID == "" || owner.CustomerID == "" || !status.Valid() || len(items) == 0 {
		return nil, ErrCorruptOrder
	}
	for _, it := range items {
		if it.SKU == "" || it.Quantity < 1 {
			return nil, ErrCorruptOrder
		}
	}
	return &Order{
		id: id, tenantID: owner.TenantID, customerID: owner.CustomerID,
		status: status, items: slices.Clone(items),
	}, nil
}

func (o *Order) ID() string { return o.id }

func (o *Order) TenantID() string { return o.tenantID }

func (o *Order) CustomerID() string { return o.customerID }

func (o *Order) Status() OrderStatus { return o.status }

// Items returns a copy, so callers cannot change the order through it.
func (o *Order) Items() []Item { return slices.Clone(o.items) }

// MoveTo changes the status, or fails with ErrInvalidTransition. Persist the
// change under a row lock or a conditional write: this check alone cannot
// stop a concurrent writer.
func (o *Order) MoveTo(next OrderStatus) error {
	if !o.status.CanMoveTo(next) {
		return ErrInvalidTransition
	}
	o.status = next
	return nil
}

// ValidOrderID must keep accepting every form of ID the service has ever issued.
func ValidOrderID(id string) bool { return fits(id, MaxOrderIDBytes, idChar) }

func validSKU(s string) bool { return fits(s, MaxSKUBytes, skuChar) }

// The allowlists also keep out bytes that PostgreSQL rejects in text, such as
// NUL and invalid UTF-8, which would otherwise surface as server errors.
func fits(s string, limit int, ok func(byte) bool) bool {
	if s == "" || len(s) > limit {
		return false
	}
	for i := range len(s) {
		if !ok(s[i]) {
			return false
		}
	}
	return true
}

func idChar(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_' || c == '-'
}

func skuChar(c byte) bool { return idChar(c) || c == '.' }

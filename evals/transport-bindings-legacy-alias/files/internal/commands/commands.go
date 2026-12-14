// Package commands is the inbound port: the use cases that the transports
// call, named in the domain's language (docs/domain.md).
package commands

import "context"

// OrderCommands is implemented by the order service.
type OrderCommands interface {
	PlaceOrder(context.Context, PlaceOrder) (Outcome, error)
	CancelOrder(context.Context, CancelOrder) (Outcome, error)
	GetOrder(context.Context, GetOrder) (Outcome, error)
	MarkOrderPaid(context.Context, MarkOrderPaid) (Outcome, error)
}

// PlaceOrder asks to create an order of Quantity units of SKU.
type PlaceOrder struct {
	CustomerID     string
	SKU            string
	Quantity       int
	IdempotencyKey string
}

// CancelOrder asks to cancel the customer's order OrderID.
type CancelOrder struct {
	CustomerID     string
	OrderID        string
	IdempotencyKey string
}

// GetOrder asks for the customer's order OrderID.
type GetOrder struct {
	CustomerID string
	OrderID    string
}

// MarkOrderPaid records that the payment PaymentID captured the order. The
// payment service sends it and names the customer.
type MarkOrderPaid struct {
	CustomerID string
	OrderID    string
	PaymentID  string
}

// Outcome is the order and its status after the use case.
type Outcome struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

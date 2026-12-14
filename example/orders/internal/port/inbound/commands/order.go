// Package commands holds the use cases that transports call. TenantID and
// CustomerID in every command come from the verified caller, never from request
// fields.
package commands

import "context"

// OrderCommands holds the service's use cases. Each transport binds its
// operations to them under the operations' published names, which may differ,
// such as a legacy one: docs/domain.md § Use cases lists the bindings, and the
// adapters' tests hold them to it.
type OrderCommands interface {
	PlaceOrder(context.Context, PlaceOrderCommand) (PlaceOrderResult, error)
	CancelOrder(context.Context, CancelOrderCommand) (CancelOrderResult, error)
	GetOrder(context.Context, GetOrderCommand) (GetOrderResult, error)
}

// PlaceOrderCommand carries one IdempotencyKey per intended order.
type PlaceOrderCommand struct {
	TenantID       string
	CustomerID     string
	Items          []OrderItem
	IdempotencyKey string
}

// PlaceOrderResult is the order that the key created. Status is the status
// at creation: a replay returns PLACED even after the order changed.
type PlaceOrderResult struct {
	OrderID string
	Status  string
}

// CancelOrderCommand carries one IdempotencyKey per cancellation.
type CancelOrderCommand struct {
	TenantID       string
	CustomerID     string
	OrderID        string
	IdempotencyKey string
}

// CancelOrderResult is the outcome that the key recorded: the order and its
// status after the cancellation.
type CancelOrderResult struct {
	OrderID string
	Status  string
}

type GetOrderCommand struct {
	TenantID   string
	CustomerID string
	OrderID    string
}

// GetOrderResult holds the order as it is now.
type GetOrderResult struct {
	Order Order
}

// Order keeps Items in the order in which they were placed.
type Order struct {
	OrderID string
	Status  string
	Items   []OrderItem
}

type OrderItem struct {
	SKU      string
	Quantity int32
}

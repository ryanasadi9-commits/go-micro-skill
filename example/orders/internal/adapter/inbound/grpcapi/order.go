package grpcapi

import (
	"context"
	"errors"

	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/grpcserver"
)

var errNoIdentity = errors.New("grpcapi: no verified identity in context")

// orderServer embeds Unimplemented so that the build keeps working when the
// proto gains an RPC; the policy test then fails until the RPC has a rule.
type orderServer struct {
	ordersv1.UnimplementedOrderServiceServer
	orders commands.OrderCommands
}

func (s orderServer) PlaceOrder(
	ctx context.Context,
	req *ordersv1.PlaceOrderRequest,
) (*ordersv1.PlaceOrderResponse, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, errNoIdentity
	}
	res, err := s.orders.PlaceOrder(ctx, commands.PlaceOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		Items:          toCommandItems(req.GetItems()),
		IdempotencyKey: req.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, err
	}
	return &ordersv1.PlaceOrderResponse{
		Meta:    grpcserver.ResponseMeta(req.GetMeta()),
		OrderId: res.OrderID,
		Status:  ProtoStatus(res.Status),
	}, nil
}

func (s orderServer) CancelOrder(
	ctx context.Context,
	req *ordersv1.CancelOrderRequest,
) (*ordersv1.CancelOrderResponse, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, errNoIdentity
	}
	res, err := s.orders.CancelOrder(ctx, commands.CancelOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		OrderID:        req.GetOrderId(),
		IdempotencyKey: req.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, err
	}
	return &ordersv1.CancelOrderResponse{
		Meta:    grpcserver.ResponseMeta(req.GetMeta()),
		OrderId: res.OrderID,
		Status:  ProtoStatus(res.Status),
	}, nil
}

func (s orderServer) GetOrder(ctx context.Context, req *ordersv1.GetOrderRequest) (*ordersv1.GetOrderResponse, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, errNoIdentity
	}
	res, err := s.orders.GetOrder(ctx, commands.GetOrderCommand{
		TenantID:   id.TenantID,
		CustomerID: id.Subject,
		OrderID:    req.GetOrderId(),
	})
	if err != nil {
		return nil, err
	}
	return &ordersv1.GetOrderResponse{Meta: grpcserver.ResponseMeta(req.GetMeta()), Order: toProtoOrder(res.Order)}, nil
}

func toCommandItems(items []*ordersv1.OrderItem) []commands.OrderItem {
	out := make([]commands.OrderItem, len(items))
	for i, it := range items {
		out[i] = commands.OrderItem{SKU: it.GetSku(), Quantity: it.GetQuantity()}
	}
	return out
}

func toProtoOrder(o commands.Order) *ordersv1.Order {
	items := make([]*ordersv1.OrderItem, len(o.Items))
	for i, it := range o.Items {
		items[i] = &ordersv1.OrderItem{Sku: it.SKU, Quantity: it.Quantity}
	}
	return &ordersv1.Order{OrderId: o.OrderID, Status: ProtoStatus(o.Status), Items: items}
}

func ProtoStatus(s string) ordersv1.OrderStatus {
	switch s {
	case "PLACED":
		return ordersv1.OrderStatus_ORDER_STATUS_PLACED
	case "PAID":
		return ordersv1.OrderStatus_ORDER_STATUS_PAID
	case "CANCELLED":
		return ordersv1.OrderStatus_ORDER_STATUS_CANCELLED
	default:
		return ordersv1.OrderStatus_ORDER_STATUS_UNSPECIFIED
	}
}

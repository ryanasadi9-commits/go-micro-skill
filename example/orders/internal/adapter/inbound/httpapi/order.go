package httpapi

import (
	"errors"
	"net/http"

	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/jsonbody"
)

var errNoIdentity = errors.New("httpapi: no verified identity in context")

type orderHandler struct {
	orders  commands.OrderCommands
	maxBody int64
}

type PlaceOrderRequest struct {
	Items []OrderItem `json:"items"`
}

type OrderItem struct {
	SKU      string `json:"sku"`
	Quantity int32  `json:"quantity"`
}

type Order struct {
	OrderID string      `json:"order_id"`
	Status  string      `json:"status"`
	Items   []OrderItem `json:"items,omitempty"`
}

func (h orderHandler) placeOrder(w http.ResponseWriter, r *http.Request) error {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	var body PlaceOrderRequest
	if err := jsonbody.Decode(w, r, h.maxBody, &body); err != nil {
		return err
	}
	items := make([]commands.OrderItem, len(body.Items))
	for i, it := range body.Items {
		items[i] = commands.OrderItem{SKU: it.SKU, Quantity: it.Quantity}
	}
	res, err := h.orders.PlaceOrder(r.Context(), commands.PlaceOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		Items:          items,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	httpserver.WriteJSON(w, http.StatusCreated, Order{OrderID: res.OrderID, Status: res.Status})
	return nil
}

func (h orderHandler) cancelOrder(w http.ResponseWriter, r *http.Request) error {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	res, err := h.orders.CancelOrder(r.Context(), commands.CancelOrderCommand{
		TenantID:       id.TenantID,
		CustomerID:     id.Subject,
		OrderID:        r.PathValue("id"),
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		return err
	}
	httpserver.WriteJSON(w, http.StatusOK, Order{OrderID: res.OrderID, Status: res.Status})
	return nil
}

func (h orderHandler) getOrder(w http.ResponseWriter, r *http.Request) error {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		return errNoIdentity
	}
	res, err := h.orders.GetOrder(r.Context(), commands.GetOrderCommand{
		TenantID:   id.TenantID,
		CustomerID: id.Subject,
		OrderID:    r.PathValue("id"),
	})
	if err != nil {
		return err
	}
	items := make([]OrderItem, len(res.Order.Items))
	for i, it := range res.Order.Items {
		items[i] = OrderItem{SKU: it.SKU, Quantity: it.Quantity}
	}
	httpserver.WriteJSON(w, http.StatusOK, Order{OrderID: res.Order.OrderID, Status: res.Order.Status, Items: items})
	return nil
}

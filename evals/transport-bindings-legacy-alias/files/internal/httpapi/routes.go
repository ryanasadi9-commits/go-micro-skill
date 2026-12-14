// Package httpapi serves the public HTTP API. The API gateway verifies the
// caller and passes the customer in X-Customer-ID.
package httpapi

import (
	"encoding/json"
	"net/http"

	"example.com/orders/internal/commands"
)

type route struct {
	pattern   string
	operation string // the published name, as in README.md
	handle    func(commands.OrderCommands) http.HandlerFunc
}

var routes = []route{
	{"POST /v1/orders", "placeOrder", placeOrder},
	{"POST /v1/orders/{id}/cancel", "cancelOrder", cancelOrder},
	{"GET /v1/orders/{id}", "getOrder", getOrder},
}

// Operations returns the published operation name of every route, by
// pattern.
func Operations() map[string]string {
	ops := map[string]string{}
	for _, rt := range routes {
		ops[rt.pattern] = rt.operation
	}
	return ops
}

// Handler serves the routes.
func Handler(orders commands.OrderCommands) http.Handler {
	mux := http.NewServeMux()
	for _, rt := range routes {
		mux.Handle(rt.pattern, rt.handle(orders))
	}
	return mux
}

func placeOrder(orders commands.OrderCommands) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SKU      string `json:"sku"`
			Quantity int    `json:"quantity"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_BODY")
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			writeError(w, http.StatusBadRequest, "IDEMPOTENCY_KEY_REQUIRED")
			return
		}
		out, err := orders.PlaceOrder(r.Context(), commands.PlaceOrder{
			CustomerID: r.Header.Get("X-Customer-ID"), SKU: body.SKU, Quantity: body.Quantity, IdempotencyKey: key,
		})
		respond(w, out, err)
	}
}

func cancelOrder(orders commands.OrderCommands) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			writeError(w, http.StatusBadRequest, "IDEMPOTENCY_KEY_REQUIRED")
			return
		}
		out, err := orders.CancelOrder(r.Context(), commands.CancelOrder{
			CustomerID: r.Header.Get("X-Customer-ID"), OrderID: r.PathValue("id"), IdempotencyKey: key,
		})
		respond(w, out, err)
	}
}

func getOrder(orders commands.OrderCommands) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := orders.GetOrder(r.Context(), commands.GetOrder{
			CustomerID: r.Header.Get("X-Customer-ID"), OrderID: r.PathValue("id"),
		})
		respond(w, out, err)
	}
}

func respond(w http.ResponseWriter, out commands.Outcome, err error) {
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func writeError(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"reason": reason}})
}

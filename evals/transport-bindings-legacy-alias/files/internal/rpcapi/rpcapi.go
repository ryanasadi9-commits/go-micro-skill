// Package rpcapi serves the internal RPC API, POST /rpc/{method} with a
// JSON body, which only other services inside the cluster can reach.
package rpcapi

import (
	"context"
	"encoding/json"
	"net/http"

	"example.com/orders/internal/commands"
)

type method func(ctx context.Context, orders commands.OrderCommands, body json.RawMessage) (commands.Outcome, error)

// Methods are the RPCs, by published name.
var Methods = map[string]method{
	"PlaceOrder": func(ctx context.Context, orders commands.OrderCommands, body json.RawMessage) (commands.Outcome, error) {
		var c commands.PlaceOrder
		if err := json.Unmarshal(body, &c); err != nil {
			return commands.Outcome{}, err
		}
		return orders.PlaceOrder(ctx, c)
	},
	"CancelOrder": func(ctx context.Context, orders commands.OrderCommands, body json.RawMessage) (commands.Outcome, error) {
		var c commands.CancelOrder
		if err := json.Unmarshal(body, &c); err != nil {
			return commands.Outcome{}, err
		}
		return orders.CancelOrder(ctx, c)
	},
	"GetOrder": func(ctx context.Context, orders commands.OrderCommands, body json.RawMessage) (commands.Outcome, error) {
		var c commands.GetOrder
		if err := json.Unmarshal(body, &c); err != nil {
			return commands.Outcome{}, err
		}
		return orders.GetOrder(ctx, c)
	},
	"MarkOrderPaid": func(ctx context.Context, orders commands.OrderCommands, body json.RawMessage) (commands.Outcome, error) {
		var c commands.MarkOrderPaid
		if err := json.Unmarshal(body, &c); err != nil {
			return commands.Outcome{}, err
		}
		return orders.MarkOrderPaid(ctx, c)
	},
}

// Handler serves the methods.
func Handler(orders commands.OrderCommands) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m, ok := Methods[r.PathValue("method")]
		if r.Method != http.MethodPost || !ok {
			http.NotFound(w, r)
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			http.Error(w, `{"error":{"reason":"INVALID_BODY"}}`, http.StatusBadRequest)
			return
		}
		out, err := m(r.Context(), orders, body)
		if err != nil {
			http.Error(w, `{"error":{"reason":"INTERNAL"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}

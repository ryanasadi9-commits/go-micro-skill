// Package httpapi serves the HTTP API.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"example.com/orders/internal/order"
)

// Handler serves the routes.
func Handler(s *order.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/orders", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Items []order.Item `json:"items"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeError(w, order.ErrInvalidOrder)
			return
		}
		o, err := s.PlaceOrder(r.Context(), body.Items)
		respond(w, http.StatusCreated, o, err)
	})
	cancel := func(w http.ResponseWriter, r *http.Request) {
		o, err := s.CancelOrder(r.Context(), r.PathValue("id"))
		respond(w, http.StatusOK, o, err)
	}
	mux.HandleFunc("POST /v1/orders/{id}/cancel", cancel)
	// The route of cancel before v2, kept for partners on the old API.
	// Deprecated.
	mux.HandleFunc("POST /v1/orders/{id}/void", cancel)
	mux.HandleFunc("GET /v1/orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		o, err := s.GetOrder(r.Context(), r.PathValue("id"))
		respond(w, http.StatusOK, o, err)
	})
	return mux
}

func respond(w http.ResponseWriter, status int, o order.Order, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(o)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, order.ErrInvalidOrder):
		status = http.StatusBadRequest
	case errors.Is(err, order.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, order.ErrNotCancellable):
		status = http.StatusConflict
	case errors.Is(err, order.ErrPaymentFailed):
		status = http.StatusPaymentRequired
	}
	reason := "INTERNAL"
	if status != http.StatusInternalServerError {
		reason = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"reason": reason}})
}

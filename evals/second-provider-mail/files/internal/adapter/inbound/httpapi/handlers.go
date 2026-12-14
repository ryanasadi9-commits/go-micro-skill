// Package httpapi serves the receipt API that the checkout service calls on
// the internal network.
package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/acme/receipts/internal/domain"
	"github.com/acme/receipts/internal/port/inbound/commands"
)

// NewHandler returns the API's routes.
func NewHandler(receipts commands.ReceiptCommands) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/receipts", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TenantID    string `json:"tenant_id"`
			OrderID     string `json:"order_id"`
			To          string `json:"to"`
			AmountMinor int64  `json:"amount_minor"`
			Currency    string `json:"currency"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_BODY", "the body must be a JSON receipt")
			return
		}
		got, err := receipts.SendReceipt(r.Context(), commands.SendReceiptCommand(req))
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"provider_ref": got.ProviderRef})
	})
	return mux
}

func writeDomainError(w http.ResponseWriter, err error) {
	var de *domain.Error
	switch {
	case errors.Is(err, domain.ErrInvalidReceipt), errors.Is(err, domain.ErrMessageRejected):
		errors.As(err, &de)
		writeError(w, http.StatusBadRequest, de.Reason, de.Message)
	case errors.Is(err, domain.ErrProviderUnavailable):
		writeError(w, http.StatusServiceUnavailable, domain.ErrProviderUnavailable.Reason, domain.ErrProviderUnavailable.Message)
	default:
		slog.Error("send receipt failed", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, reason, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"reason": reason, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client went away; nothing to do
}

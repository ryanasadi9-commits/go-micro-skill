// Package httpapi serves the API. The gateway in front of it authenticates the
// caller and sets X-Tenant-ID.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/acme/billing/internal/store"
)

const pageSize = 50

type Pages interface {
	Page(ctx context.Context, tenantID string, page, size int) ([]store.Subscription, int, error)
}

func List(pages Pages) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenantID := r.Header.Get("X-Tenant-ID")
		if tenantID == "" {
			http.Error(w, "no tenant", http.StatusUnauthorized)
			return
		}
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || page < 1 {
			page = 1
		}
		subs, total, err := pages.Page(r.Context(), tenantID, page, pageSize)
		if err != nil {
			slog.ErrorContext(r.Context(), "list subscriptions", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"subscriptions": subs, "total": total})
	})
}

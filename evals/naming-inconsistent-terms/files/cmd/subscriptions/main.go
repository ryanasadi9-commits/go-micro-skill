// Command subscriptions serves the membership API on :8080 and renews due
// subscriptions every minute.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/acme/subscriptions/internal/billing"
	"github.com/acme/subscriptions/internal/httpapi"
)

func main() {
	store := billing.NewBillingStore(time.Now)
	go func() {
		for range time.Tick(time.Minute) {
			if n := store.ProcessData(); n > 0 {
				slog.Info("renewed", "count", n)
			}
		}
	}()
	srv := &http.Server{Addr: ":8080", Handler: httpapi.NewHandler(store), ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("subscriptions stopped", "err", err)
		os.Exit(1)
	}
}

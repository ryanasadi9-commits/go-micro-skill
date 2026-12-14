// Command shipping serves the consignment API on :8080 and logs the events
// it would publish to partners.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/acme/shipping/internal/consignment"
	"github.com/acme/shipping/internal/httpapi"
)

type logPublisher struct{}

func (logPublisher) Publish(e consignment.Event) {
	slog.Info("event", "type", e.Type, "consignment_id", e.ConsignmentID, "status", e.Status)
}

func main() {
	svc := consignment.NewService(time.Now, logPublisher{})
	srv := &http.Server{Addr: ":8080", Handler: httpapi.NewHandler(svc), ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("shipping stopped", "err", err)
		os.Exit(1)
	}
}

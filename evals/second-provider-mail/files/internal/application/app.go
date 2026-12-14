// Package application wires the service together and runs it.
package application

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/acme/receipts/configs"
	"github.com/acme/receipts/internal/adapter/inbound/httpapi"
	"github.com/acme/receipts/internal/adapter/outbound/postbox"
	"github.com/acme/receipts/internal/service"
)

// Run loads the configuration, serves until ctx ends, then drains for up to
// 10 seconds.
func Run(ctx context.Context) error {
	cfg, err := configs.Load()
	if err != nil {
		return err
	}
	mail, err := postbox.New(cfg.Postbox)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewHandler(service.NewReceiptService(mail)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	served := make(chan error, 1)
	go func() { served <- srv.ListenAndServe() }()
	select {
	case err := <-served:
		return fmt.Errorf("http: %w", err)
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http shutdown: %w", err)
	}
	return nil
}

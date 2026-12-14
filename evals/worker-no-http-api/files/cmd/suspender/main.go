// Command suspender suspends the accounts of overdue invoices.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/acme/suspender/internal/suspender"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("suspender stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := suspender.Load()
	if err != nil {
		return err
	}
	opts := []nats.Option{nats.Name("suspender"), nats.MaxReconnects(-1)}
	if cfg.NATSCredsFile != "" {
		opts = append(opts, nats.UserCredentials(cfg.NATSCredsFile))
	}
	nc, err := nats.Connect(cfg.NATSURL, opts...)
	if err != nil {
		return fmt.Errorf("connect to NATS: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	w, err := suspender.New(ctx, cfg, js)
	if err != nil {
		nc.Close()
		return err
	}
	slog.Info("suspender started", "stream", cfg.Stream, "consumer", cfg.Consumer, "suspend_after_days", cfg.SuspendAfterDays)

	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	select {
	case err := <-done:
		nc.Close()
		return err
	case <-ctx.Done():
	}
	select {
	case err := <-done:
		if err != nil {
			nc.Close()
			return err
		}
	case <-time.After(cfg.ShutdownTimeout):
		slog.Warn("shutdown timed out; the event in hand is redelivered after the ack wait")
	}
	// Send the last acknowledgements before closing.
	if err := nc.FlushTimeout(5 * time.Second); err != nil {
		slog.Warn("flush failed; unacknowledged events are redelivered after the ack wait", "error", err)
	}
	nc.Close()
	return nil
}

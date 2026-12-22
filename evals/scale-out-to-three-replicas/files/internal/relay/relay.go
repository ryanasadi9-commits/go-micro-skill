// Package relay publishes the outbox.
package relay

import (
	"context"
	"log/slog"
	"time"

	"github.com/acme/billing/internal/store"
)

type Outbox interface {
	Unsent(ctx context.Context) ([]store.Event, error)
	MarkSent(ctx context.Context, id int64) error
}

type Publisher interface {
	Publish(ctx context.Context, subject string, payload []byte) error
}

type Relay struct {
	Outbox    Outbox
	Publisher Publisher
}

const (
	minWait = 200 * time.Millisecond
	maxWait = 30 * time.Second
)

// Run publishes unsent events until ctx ends. It waits longer after a failure.
func (r *Relay) Run(ctx context.Context) {
	wait := minWait
	for {
		if err := r.Drain(ctx); err != nil {
			slog.ErrorContext(ctx, "publish outbox", "error", err)
			wait = min(wait*2, maxWait)
		} else {
			wait = minWait
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Drain publishes one batch in order and stops at the first failure.
func (r *Relay) Drain(ctx context.Context) error {
	events, err := r.Outbox.Unsent(ctx)
	if err != nil {
		return err
	}
	for _, e := range events {
		if err := r.Publisher.Publish(ctx, e.Subject, e.Payload); err != nil {
			return err
		}
		if err := r.Outbox.MarkSent(ctx, e.ID); err != nil {
			return err
		}
	}
	return nil
}

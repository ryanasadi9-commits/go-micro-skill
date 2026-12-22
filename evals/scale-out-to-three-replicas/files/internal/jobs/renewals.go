// Package jobs holds the scheduled work.
package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/acme/billing/internal/store"
)

type Subscriptions interface {
	Due(ctx context.Context, now time.Time) ([]store.Subscription, error)
	Renew(ctx context.Context, sub store.Subscription) error
}

// Renewals renews due subscriptions every 5 minutes until ctx ends.
func Renewals(ctx context.Context, subs Subscriptions) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		renewDue(ctx, subs, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func renewDue(ctx context.Context, subs Subscriptions, now time.Time) {
	due, err := subs.Due(ctx, now)
	if err != nil {
		slog.ErrorContext(ctx, "list due subscriptions", "error", err)
		return
	}
	for _, sub := range due {
		if err := subs.Renew(ctx, sub); err != nil {
			slog.ErrorContext(ctx, "renew subscription", "id", sub.ID, "error", err)
		}
	}
}

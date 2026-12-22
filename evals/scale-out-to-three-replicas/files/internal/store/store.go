// Package store holds the service's SQL.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type Subscription struct {
	ID          int64     `json:"id"`
	TenantID    string    `json:"-"`
	Plan        string    `json:"plan"`
	AmountMinor int64     `json:"amount_minor"`
	RenewsAt    time.Time `json:"renews_at"`
}

type Event struct {
	ID      int64
	Subject string
	Payload []byte
}

type Store struct{ DB *sql.DB }

func (s *Store) Due(ctx context.Context, now time.Time) ([]Subscription, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, tenant_id, plan, amount_minor, renews_at FROM subscriptions WHERE renews_at <= $1`, now)
	if err != nil {
		return nil, err
	}
	return scan(rows)
}

// Renew moves a subscription to its next period and records the event.
func (s *Store) Renew(ctx context.Context, sub Subscription) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`UPDATE subscriptions SET renews_at = renews_at + interval '1 month' WHERE id = $1`, sub.ID); err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"subscription_id": sub.ID, "tenant_id": sub.TenantID, "amount_minor": sub.AmountMinor,
	})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO outbox (subject, payload) VALUES ('subscription.renewed', $1)`, payload); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Unsent(ctx context.Context) ([]Event, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, subject, payload FROM outbox WHERE sent_at IS NULL ORDER BY id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var events []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Subject, &e.Payload); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (s *Store) MarkSent(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outbox SET sent_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) Page(ctx context.Context, tenantID string, page, size int) ([]Subscription, int, error) {
	var total int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT count(*) FROM subscriptions WHERE tenant_id = $1`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, tenant_id, plan, amount_minor, renews_at FROM subscriptions
		  WHERE tenant_id = $1 ORDER BY renews_at LIMIT $2 OFFSET $3`,
		tenantID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	subs, err := scan(rows)
	return subs, total, err
}

func scan(rows *sql.Rows) ([]Subscription, error) {
	defer func() { _ = rows.Close() }()
	var subs []Subscription
	for rows.Next() {
		var s Subscription
		if err := rows.Scan(&s.ID, &s.TenantID, &s.Plan, &s.AmountMinor, &s.RenewsAt); err != nil {
			return nil, err
		}
		subs = append(subs, s)
	}
	return subs, rows.Err()
}

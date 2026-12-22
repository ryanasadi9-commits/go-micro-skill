// Package idempotency keeps one row per claimed key in the idempotency_keys
// table, so a retried write returns its first result instead of running again.
package idempotency

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/errs"
)

type Key struct {
	TenantID    string
	Scoped      string // the caller's key within its scope, such as the operation and the customer
	Fingerprint string // a digest of the request, to tell a retry from a reuse
}

var ErrKeyReused = errors.New("idempotency: key was used for a different request")

// Claim claims key for this transaction. claimed is true when this
// transaction now owns the key and must do the work. Otherwise another
// transaction committed the key first, and Claim returns the result it
// recorded, or ErrKeyReused if that request differed.
//
// Call it before reading any mutable state: a replay must get the recorded
// result even when the state has changed since.
func Claim(ctx context.Context, tx pgx.Tx, key Key) (saved []byte, claimed bool, err error) {
	// If another transaction holds an uncommitted claim, this insert waits
	// for it (up to lock_timeout), then claims the key if that transaction
	// rolled back, or does nothing if it committed.
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (tenant_id, scoped_key, fingerprint)
		VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, scoped_key) DO NOTHING`,
		key.TenantID, key.Scoped, key.Fingerprint)
	if err != nil {
		return nil, false, fmt.Errorf("claim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil, true, nil
	}
	// A new statement takes a new READ COMMITTED snapshot, so it sees the
	// row the other transaction committed. The insert above cannot.
	var fingerprint string
	err = tx.QueryRow(ctx, `
		SELECT fingerprint, result FROM idempotency_keys
		 WHERE tenant_id = $1 AND scoped_key = $2`,
		key.TenantID, key.Scoped).Scan(&fingerprint, &saved)
	switch {
	case errors.Is(err, pgx.ErrNoRows): // deleted in between, by Prune
		return nil, false, fmt.Errorf("%w: idempotency key vanished during claim", errs.ErrConflict)
	case err != nil:
		return nil, false, fmt.Errorf("read idempotency key: %w", err)
	case fingerprint != key.Fingerprint:
		return nil, false, ErrKeyReused
	case saved == nil:
		return nil, false, errors.New("idempotency key was committed without a result")
	}
	return saved, false, nil
}

// Complete runs in the same transaction as the work it records.
func Complete(ctx context.Context, tx pgx.Tx, key Key, outcome any) error {
	result, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("encode idempotency result: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE idempotency_keys SET result = $3
		 WHERE tenant_id = $1 AND scoped_key = $2 AND result IS NULL`,
		key.TenantID, key.Scoped, result)
	if err != nil {
		return fmt.Errorf("record idempotency result: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("record idempotency result: claimed key not found")
	}
	return nil
}

// Prune deletes the keys older than retention, batch rows at a time, so no
// delete holds locks or produces dead rows for long. A retry later than that
// runs again as a new request.
func Prune(ctx context.Context, pool *pgxpool.Pool, retention time.Duration, batch int) (deleted int64, err error) {
	for {
		tag, err := pool.Exec(ctx, `
			DELETE FROM idempotency_keys
			 WHERE ctid IN (SELECT ctid FROM idempotency_keys
			                 WHERE created_at < now() - make_interval(secs => $1)
			                 ORDER BY created_at LIMIT $2)`,
			retention.Seconds(), batch)
		if err != nil {
			return deleted, fmt.Errorf("delete old idempotency keys: %w", err)
		}
		deleted += tag.RowsAffected()
		if tag.RowsAffected() < int64(batch) {
			return deleted, nil
		}
	}
}

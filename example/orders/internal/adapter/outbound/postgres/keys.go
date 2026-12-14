package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
)

// claimKey claims key for this transaction. claimed is true when this
// transaction now owns the key and must do the work. Otherwise another
// transaction committed the key first, and claimKey returns the result it
// recorded, or domain.ErrIdempotencyKeyReused if that request differed.
//
// Call it before reading any mutable state: a replay must get the recorded
// result even when the state has changed since.
func claimKey(ctx context.Context, tx pgx.Tx, tenantID string, key repository.IdempotencyKey) (saved []byte, claimed bool, err error) {
	// If another transaction holds an uncommitted claim, this insert waits
	// for it (up to lock_timeout), then claims the key if that transaction
	// rolled back, or does nothing if it committed.
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_keys (tenant_id, scoped_key, fingerprint)
		VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, scoped_key) DO NOTHING`,
		tenantID, key.Scoped, key.Fingerprint)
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
		tenantID, key.Scoped).Scan(&fingerprint, &saved)
	switch {
	case errors.Is(err, pgx.ErrNoRows): // deleted in between, e.g. by retention cleanup
		return nil, false, fmt.Errorf("%w: idempotency key vanished during claim", errs.ErrConflict)
	case err != nil:
		return nil, false, fmt.Errorf("read idempotency key: %w", err)
	case fingerprint != key.Fingerprint:
		return nil, false, domain.ErrIdempotencyKeyReused
	case saved == nil:
		return nil, false, errors.New("idempotency key was committed without a result")
	}
	return saved, false, nil
}

// completeKey runs in the same transaction as the work it records.
func completeKey(ctx context.Context, tx pgx.Tx, tenantID string, key repository.IdempotencyKey, outcome any) error {
	result, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("encode idempotency result: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE idempotency_keys SET result = $3
		 WHERE tenant_id = $1 AND scoped_key = $2 AND result IS NULL`,
		tenantID, key.Scoped, result)
	if err != nil {
		return fmt.Errorf("record idempotency result: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("record idempotency result: claimed key not found")
	}
	return nil
}

package idempotency_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/pkg/idempotency"
	"github.com/yourorg/orders/pkg/pgdb"
	"github.com/yourorg/orders/pkg/pgtest"
)

func key(scoped string) idempotency.Key {
	return idempotency.Key{TenantID: "t1", Scoped: scoped, Fingerprint: "f1"}
}

// do claims key and records outcome, as a keyed write does, and returns what a
// replay would see.
func do(t *testing.T, pool *pgxpool.Pool, k idempotency.Key, outcome string) (saved string, claimed bool, err error) {
	t.Helper()
	err = pgdb.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		result, fresh, err := idempotency.Claim(t.Context(), tx, k)
		if err != nil {
			return err
		}
		saved, claimed = string(result), fresh
		if !fresh {
			return nil
		}
		return idempotency.Complete(t.Context(), tx, k, outcome)
	})
	return saved, claimed, err
}

func TestAReplayGetsTheRecordedResultAndAReuseIsRefused(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	if _, claimed, err := do(t, pool, key("k1"), "first"); err != nil || !claimed {
		t.Fatalf("first: %v, %v", claimed, err)
	}
	if saved, claimed, err := do(t, pool, key("k1"), "second"); err != nil || claimed || saved != `"first"` {
		t.Fatalf("replay: %q, %v, %v", saved, claimed, err)
	}
	other := key("k1")
	other.Fingerprint = "f2"
	if _, _, err := do(t, pool, other, "third"); !errors.Is(err, idempotency.ErrKeyReused) {
		t.Fatalf("reuse: %v", err)
	}
}

func TestWaitingOnAnUnfinishedClaimTimesOutAsConflict(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, claimed, err := idempotency.Claim(t.Context(), tx, key("k1")); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	// Another request with the same key waits for the first one, at most
	// lock_timeout, and then fails with a retryable conflict.
	if _, _, err := do(t, pool, key("k1"), "second"); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("got %v", err)
	}
}

func TestPruneDeletesOnlyOldKeysInBatches(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	for i := range 5 {
		if _, _, err := do(t, pool, key(fmt.Sprintf("old-%d", i)), "x"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(
		t.Context(),
		"UPDATE idempotency_keys SET created_at = now() - interval '2 days'",
	); err != nil {
		t.Fatal(err)
	}
	if _, _, err := do(t, pool, key("new"), "x"); err != nil {
		t.Fatal(err)
	}
	deleted, err := idempotency.Prune(t.Context(), pool, 24*time.Hour, 2)
	if err != nil || deleted != 5 {
		t.Fatalf("deleted %d, %v; want the 5 old keys", deleted, err)
	}
	var left int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM idempotency_keys").Scan(&left); err != nil || left != 1 {
		t.Fatalf("%d keys left, %v", left, err)
	}
}

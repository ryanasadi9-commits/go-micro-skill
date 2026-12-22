package pgdb_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/pkg/pgdb"
	"github.com/yourorg/orders/pkg/pgtest"
)

func TestStatementTimeoutIsUnavailable(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	err := pgdb.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL statement_timeout = 50"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "SELECT pg_sleep(1)")
		return err
	})
	if !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestUnreachableDatabaseIsUnavailable(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://app@127.0.0.1:1/app?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(t.Context(), "SELECT 1")
	if err := pgdb.Classify(err); !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("a database that refuses connections: got %v, want Unavailable", err)
	}
}

func TestServerRestartCodesAreUnavailable(t *testing.T) {
	for _, code := range []string{"53300", "57P01", "57P02", "57P03"} {
		if err := pgdb.Classify(&pgconn.PgError{Code: code}); !errors.Is(err, errs.ErrUnavailable) {
			t.Errorf("SQLSTATE %s: got %v, want Unavailable", code, err)
		}
	}
	if err := pgdb.Classify(&pgconn.PgError{Code: "28P01"}); errors.Is(err, errs.ErrUnavailable) {
		t.Error("a failed password is not transient, yet it was classified Unavailable")
	}
}

func TestInTxRetriesOnlyAbortedTransactions(t *testing.T) {
	pool := pgtest.New(t, "migrations/postgres")
	attempts := 0
	run := func(fail func(attempt int) error) error {
		attempts = 0
		return pgdb.InTx(t.Context(), pool, func(pgx.Tx) error { attempts++; return fail(attempts) })
	}
	deadlockOnce := func(attempt int) error {
		if attempt == 1 {
			return &pgconn.PgError{Code: "40P01"}
		}
		return nil
	}
	if err := run(deadlockOnce); err != nil || attempts != 2 {
		t.Fatalf("deadlock once: %v after %d attempts", err, attempts)
	}
	err := run(func(int) error { return &pgconn.PgError{Code: "40001"} })
	if !errors.Is(err, errs.ErrConflict) || attempts != pgdb.MaxTxAttempts {
		t.Fatalf("serialization failures: %v after %d attempts", err, attempts)
	}
	if err := run(
		func(int) error { return &pgconn.PgError{Code: "23505"} },
	); errors.Is(err, errs.ErrConflict) ||
		attempts != 1 {
		t.Fatalf("unique violation: %v after %d attempts", err, attempts)
	}
}

func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now() // the bubble's fake clock: no real waiting
		if err := pgdb.Backoff(t.Context(), 3); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited >= 150*time.Millisecond {
			t.Fatalf("waited %v, want under 150ms", waited)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if err := pgdb.Backoff(ctx, 3); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}

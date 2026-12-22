package pgdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/errs"
)

const (
	MaxTxAttempts   = 3
	rollbackTimeout = 2 * time.Second
)

// InTx runs fn in a READ COMMITTED transaction and commits. A transaction
// that PostgreSQL rolled back for a serialization failure or a deadlock runs
// again from the start, at most MaxTxAttempts times in total, so fn must
// have no effects outside the transaction. Any other failure, including a
// commit whose outcome is unknown, is returned without a retry.
func InTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := runTx(ctx, pool, fn)
		if err == nil || !rolledBack(err) {
			return Classify(err)
		}
		if attempt == MaxTxAttempts {
			return fmt.Errorf("%w: gave up after %d attempts: %w", errs.ErrConflict, attempt, err)
		}
		if err := Backoff(ctx, attempt); err != nil {
			return err
		}
	}
}

func runTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer rollback(ctx, tx) // runs on every path, panics included; a no-op after commit
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// rollback gets its own short budget, because ctx may already be canceled.
func rollback(ctx context.Context, tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	err := tx.Rollback(ctx)
	if err != nil && !errors.Is(err, pgx.ErrTxClosed) && !tx.Conn().IsClosed() {
		slog.WarnContext(ctx, "rollback failed", "error", err)
	}
}

// rolledBack reports whether PostgreSQL aborted the transaction for a
// serialization failure (40001) or a deadlock (40P01). Only those are known
// to have committed nothing, so only those are safe to run again.
func rolledBack(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}

func Backoff(ctx context.Context, attempt int) error {
	d := time.Duration(rand.Int64N(int64(attempt) * int64(50*time.Millisecond))) //nolint:gosec // jitter, not a secret
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Classify marks the driver failures that callers can act on. The
// classification comes first so errors.As finds it; anything else stays an
// internal error.
func Classify(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03": // lock_not_available: lock_timeout expired, e.g. a concurrent request with the same key
			return fmt.Errorf("%w: %w", errs.ErrConflict, err)
		case "57014": // query_canceled: statement_timeout expired
			return fmt.Errorf("%w: %w", errs.ErrUnavailable, err)
		case "53300",
			"57P01",
			"57P02",
			"57P03": // too many connections; shutdown, crash or start-up of the server, as in a failover
			return fmt.Errorf("%w: %w", errs.ErrUnavailable, err)
		}
		return err
	}
	// SafeToRetry covers a statement that never reached the server, but not
	// a connection that could not be made: a database that is down.
	var connectErr *pgconn.ConnectError
	if pgconn.SafeToRetry(err) || errors.As(err, &connectErr) {
		return fmt.Errorf("%w: %w", errs.ErrUnavailable, err)
	}
	return err
}

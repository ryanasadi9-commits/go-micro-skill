package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/orders/configs"
	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
	"github.com/yourorg/orders/internal/port/outbound/repository/repositorytest"
)

// testDB skips the test unless DB_TEST_URL names a database the tests may write
// to. Each test gets a new schema with the migrations applied, dropped when the
// test ends.
func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("DB_TEST_URL")
	if raw == "" {
		t.Skip("set DB_TEST_URL to run the PostgreSQL tests")
	}
	up, err := os.ReadFile("../../../../migrations/postgres/000001_create_orders.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	schema := "test_" + strings.ToLower(rand.Text())
	// Without arguments, Exec uses the simple protocol, which runs a whole
	// script in one call.
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+schema+"; SET search_path TO "+schema+";\n"+string(up)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema) // pgx sends unknown URL parameters as runtime parameters
	u.RawQuery = q.Encode()
	pool, err := NewPool(t.Context(), configs.DB{
		URL:              config.Secret(u.String()),
		ConnectTimeout:   5 * time.Second,
		StatementTimeout: 5 * time.Second,
		LockTimeout:      500 * time.Millisecond,
		IdleInTxTimeout:  10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

var alice = domain.Owner{TenantID: "t1", CustomerID: "alice"}

func newOrder(t *testing.T, id string, owner domain.Owner, items ...domain.Item) *domain.Order {
	t.Helper()
	if len(items) == 0 {
		items = []domain.Item{{SKU: "A", Quantity: 1}}
	}
	o, err := domain.NewOrder(id, owner, items)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func created(o *domain.Order) func() (*domain.Order, error) {
	return func() (*domain.Order, error) { return o, nil }
}

// The port's contract: the same suite runs against Memory, which the
// documented examples use, so both implementations behave alike.
func TestOrderRepositoryContract(t *testing.T) {
	repositorytest.OrderRepository(t, func(t *testing.T) repository.OrderRepository {
		return NewOrderRepository(testDB(t))
	})
}

func TestWaitingOnAnUnfinishedClaimTimesOutAsConflict(t *testing.T) {
	pool := testDB(t)
	repo := NewOrderRepository(pool)
	key := repository.IdempotencyKey{Scoped: "k1", Fingerprint: "f1"}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, claimed, err := claimKey(t.Context(), tx, "t1", key); err != nil || !claimed {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	// Another request with the same key waits for the first one, at most
	// lock_timeout, and then fails with a retryable conflict.
	_, err = repo.PlaceOrder(t.Context(), "t1", key, created(newOrder(t, "o2", alice)))
	if !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("got %v", err)
	}
}

func TestStatementTimeoutIsUnavailable(t *testing.T) {
	pool := testDB(t)
	err := inTx(t.Context(), pool, func(tx pgx.Tx) error {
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
	cfg, err := pgxpool.ParseConfig("postgres://orders@127.0.0.1:1/orders?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = NewOrderRepository(pool).GetOrder(t.Context(), repository.OrderRef{TenantID: "t1", CustomerID: "alice", OrderID: "o1"})
	if !errors.Is(err, errs.ErrUnavailable) {
		t.Fatalf("a database that refuses connections: got %v, want Unavailable", err)
	}
}

func TestServerRestartCodesAreUnavailable(t *testing.T) {
	for _, code := range []string{"53300", "57P01", "57P02", "57P03"} {
		if err := classify(&pgconn.PgError{Code: code}); !errors.Is(err, errs.ErrUnavailable) {
			t.Errorf("SQLSTATE %s: got %v, want Unavailable", code, err)
		}
	}
	if err := classify(&pgconn.PgError{Code: "28P01"}); errors.Is(err, errs.ErrUnavailable) {
		t.Error("a failed password is not transient, yet it was classified Unavailable")
	}
}

func TestSchemaGuards(t *testing.T) {
	pool := testDB(t)
	repo := NewOrderRepository(pool)
	if _, err := repo.PlaceOrder(t.Context(), "t1", repository.IdempotencyKey{Scoped: "p1", Fingerprint: "f"},
		created(newOrder(t, "o1", alice))); err != nil {
		t.Fatal(err)
	}
	sqlState := func(err error) string {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return pgErr.Code
		}
		return fmt.Sprint(err)
	}
	// An item cannot point at another tenant's order.
	_, err := pool.Exec(t.Context(), `INSERT INTO order_items (tenant_id, order_id, position, sku, quantity) VALUES ('t2', 'o1', 9, 'X', 1)`)
	if got := sqlState(err); got != "23503" {
		t.Errorf("cross-tenant item: %s", got)
	}
	// PostgreSQL text cannot hold NUL, which is one reason the domain
	// allowlists the characters of SKUs and order IDs.
	_, err = pool.Exec(t.Context(), "SELECT $1::text", "A\x00B")
	if got := sqlState(err); got != "22021" {
		t.Errorf("NUL in text: %s", got)
	}
}

func TestInTxRetriesOnlyAbortedTransactions(t *testing.T) {
	pool := testDB(t)
	attempts := 0
	run := func(fail func(attempt int) error) error {
		attempts = 0
		return inTx(t.Context(), pool, func(pgx.Tx) error { attempts++; return fail(attempts) })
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
	if err := run(func(int) error { return &pgconn.PgError{Code: "40001"} }); !errors.Is(err, errs.ErrConflict) || attempts != maxTxAttempts {
		t.Fatalf("serialization failures: %v after %d attempts", err, attempts)
	}
	if err := run(func(int) error { return &pgconn.PgError{Code: "23505"} }); errors.Is(err, errs.ErrConflict) || attempts != 1 {
		t.Fatalf("unique violation: %v after %d attempts", err, attempts)
	}
}

func TestBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now() // the bubble's fake clock: no real waiting
		if err := backoff(t.Context(), 3); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited >= 150*time.Millisecond {
			t.Fatalf("waited %v, want under 150ms", waited)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if err := backoff(ctx, 3); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v", err)
		}
	})
}

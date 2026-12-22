package postgres_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/orders/internal/adapter/outbound/postgres"
	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
	"github.com/yourorg/orders/internal/port/outbound/repository/repositorytest"
	"github.com/yourorg/orders/pkg/pgtest"
)

func testDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return pgtest.New(t, "migrations/postgres")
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
		return postgres.NewOrderRepository(testDB(t))
	})
}

func TestSchemaGuards(t *testing.T) {
	pool := testDB(t)
	repo := postgres.NewOrderRepository(pool)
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
	_, err := pool.Exec(
		t.Context(),
		`INSERT INTO order_items (tenant_id, order_id, position, sku, quantity) VALUES ('t2', 'o1', 9, 'X', 1)`,
	)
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

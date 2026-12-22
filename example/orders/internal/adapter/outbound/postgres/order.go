package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/orders/internal/domain"
	"github.com/yourorg/orders/internal/port/outbound/repository"
	"github.com/yourorg/orders/pkg/idempotency"
	"github.com/yourorg/orders/pkg/pgdb"
)

type OrderRepository struct {
	pool *pgxpool.Pool
}

var _ repository.OrderRepository = (*OrderRepository)(nil)

// NewOrderRepository needs the migrations in migrations/postgres applied.
func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

// selectOrder reads an order and its items in one statement, so both come
// from the same snapshot. With FOR UPDATE, a statement that waited for the
// lock returns the newest order row but items as of its start; that is safe
// because items never change after insert. It is scoped by tenant and owner:
// another customer's order reads as not found.
const selectOrder = `
SELECT o.id, o.tenant_id, o.customer_id, o.status,
       (SELECT coalesce(jsonb_agg(jsonb_build_object('sku', i.sku, 'quantity', i.quantity)
                                  ORDER BY i.position), '[]')
          FROM order_items i
         WHERE i.tenant_id = o.tenant_id AND i.order_id = o.id)
  FROM orders o
 WHERE o.tenant_id = $1 AND o.customer_id = $2 AND o.id = $3`

func (r *OrderRepository) GetOrder(ctx context.Context, ref repository.OrderRef) (*domain.Order, error) {
	o, err := scanOrder(r.pool.QueryRow(ctx, selectOrder, ref.TenantID, ref.CustomerID, ref.OrderID))
	if err != nil {
		return nil, pgdb.Classify(err)
	}
	return o, nil
}

func (r *OrderRepository) PlaceOrder(ctx context.Context, tenantID string, key repository.IdempotencyKey,
	create func() (*domain.Order, error)) (repository.OrderOutcome, error) {
	var out repository.OrderOutcome
	claimed := idempotency.Key{TenantID: tenantID, Scoped: key.Scoped, Fingerprint: key.Fingerprint}
	err := pgdb.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		saved, fresh, err := claim(ctx, tx, claimed)
		if err != nil {
			return err
		}
		if !fresh {
			out, err = decodeOutcome(saved)
			return err
		}
		o, err := create()
		if err != nil {
			return err // a rejected request rolls back the claim too, so the key stays usable
		}
		if o.TenantID() != tenantID {
			return errors.New("place order: the order and its key belong to different tenants")
		}
		if err := insertOrder(ctx, tx, o); err != nil {
			return err
		}
		out = repository.OrderOutcome{OrderID: o.ID(), Status: o.Status()}
		return idempotency.Complete(ctx, tx, claimed, toOutcomeJSON(out))
	})
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	return out, nil
}

// UpdateOrder holds the order's row lock from load to save, so concurrent
// updates of the same order wait.
func (r *OrderRepository) UpdateOrder(ctx context.Context, key repository.IdempotencyKey, ref repository.OrderRef,
	update func(*domain.Order) error) (repository.OrderOutcome, error) {
	var out repository.OrderOutcome
	claimed := idempotency.Key{TenantID: ref.TenantID, Scoped: key.Scoped, Fingerprint: key.Fingerprint}
	err := pgdb.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		saved, fresh, err := claim(ctx, tx, claimed)
		if err != nil {
			return err
		}
		if !fresh {
			out, err = decodeOutcome(saved)
			return err
		}
		o, err := scanOrder(tx.QueryRow(ctx, selectOrder+" FOR UPDATE OF o", ref.TenantID, ref.CustomerID, ref.OrderID))
		if err != nil {
			return err
		}
		if err := update(o); err != nil {
			return err // a rejected change rolls back the claim too, so the key stays usable
		}
		if _, err := tx.Exec(ctx, `
			UPDATE orders SET status = $4, updated_at = now()
			 WHERE tenant_id = $1 AND customer_id = $2 AND id = $3`,
			ref.TenantID, ref.CustomerID, ref.OrderID, o.Status()); err != nil {
			return fmt.Errorf("update order: %w", err)
		}
		out = repository.OrderOutcome{OrderID: o.ID(), Status: o.Status()}
		return idempotency.Complete(ctx, tx, claimed, toOutcomeJSON(out))
	})
	if err != nil {
		return repository.OrderOutcome{}, err
	}
	return out, nil
}

// claim reports a reused key in the domain's terms.
func claim(ctx context.Context, tx pgx.Tx, key idempotency.Key) (saved []byte, fresh bool, err error) {
	saved, fresh, err = idempotency.Claim(ctx, tx, key)
	if errors.Is(err, idempotency.ErrKeyReused) {
		return nil, false, domain.ErrIdempotencyKeyReused
	}
	return saved, fresh, err
}

func insertOrder(ctx context.Context, tx pgx.Tx, o *domain.Order) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO orders (tenant_id, id, customer_id, status) VALUES ($1, $2, $3, $4)`,
		o.TenantID(), o.ID(), o.CustomerID(), o.Status()); err != nil {
		return fmt.Errorf("insert order: %w", err)
	}
	items := o.Items()
	skus := make([]string, len(items))
	quantities := make([]int32, len(items))
	for i, it := range items {
		skus[i], quantities[i] = it.SKU, it.Quantity
	}
	// One statement for all items; position keeps the request's order.
	if _, err := tx.Exec(ctx, `
		INSERT INTO order_items (tenant_id, order_id, position, sku, quantity)
		SELECT $1, $2, t.position, t.sku, t.quantity
		  FROM unnest($3::text[], $4::integer[]) WITH ORDINALITY AS t(sku, quantity, position)`,
		o.TenantID(), o.ID(), skus, quantities); err != nil {
		return fmt.Errorf("insert order items: %w", err)
	}
	return nil
}

type itemJSON struct {
	SKU      string `json:"sku"`
	Quantity int32  `json:"quantity"`
}

func scanOrder(row pgx.Row) (*domain.Order, error) {
	var (
		id, tenantID, customerID string
		status                   domain.OrderStatus
		rows                     []itemJSON
	)
	if err := row.Scan(&id, &tenantID, &customerID, &status, &rows); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrOrderNotFound
		}
		return nil, fmt.Errorf("read order: %w", err)
	}
	items := make([]domain.Item, len(rows))
	for i, it := range rows {
		items[i] = domain.Item{SKU: it.SKU, Quantity: it.Quantity}
	}
	return domain.RestoreOrder(id, domain.Owner{TenantID: tenantID, CustomerID: customerID}, status, items)
}

// outcomeJSON is the stored replay result: only what the response needs.
type outcomeJSON struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

func toOutcomeJSON(o repository.OrderOutcome) outcomeJSON {
	return outcomeJSON{OrderID: o.OrderID, Status: string(o.Status)}
}

func decodeOutcome(saved []byte) (repository.OrderOutcome, error) {
	var o outcomeJSON
	if err := json.Unmarshal(saved, &o); err != nil {
		return repository.OrderOutcome{}, fmt.Errorf("decode idempotency result: %w", err)
	}
	status := domain.OrderStatus(o.Status)
	if o.OrderID == "" || !status.Valid() {
		return repository.OrderOutcome{}, errors.New("decode idempotency result: invalid fields")
	}
	return repository.OrderOutcome{OrderID: o.OrderID, Status: status}, nil
}

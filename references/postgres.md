# PostgreSQL

Read this when the service stores in PostgreSQL. With another SQL database the general rules carry over ([adapters](adapters.md#what-carries-over-from-the-references)); with any other store, [technology-selection](technology-selection.md#guarantees-and-their-mechanisms) maps the same guarantees to that store's mechanisms. This page shows the pool, transactions, queries and schema of `example/orders`, then concurrency control, row-level security and migrations. `// ...` and `-- ...` mark omitted lines.

How PostgreSQL provides what SKILL.md asks of every store:

| SKILL.md | In PostgreSQL |
|---|---|
| One repository method owns each atomic unit (§10) | A transaction begun and committed in one public method; private helpers take the open `pgx.Tx` ([transactions](#transactions)) |
| The store's limits are in force at startup (§10) | `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` on every connection, checked at startup ([pool and session limits](#pool-and-session-limits)) |
| Limits ordered so the inner one fires first (§7) | lock timeout < statement timeout < the request budget |
| Values are bound, never concatenated (§2, rule 5) | `$n` parameters ([queries](#queries)) |
| Refusals become domain errors (§6) | SQLSTATE codes and constraint names ([transactions](#transactions)) |
| Invariants shared by replicas live at the state owner (§2, rule 5) | Constraints, row locks and conditional updates ([concurrency control](#concurrency-control)) |
| Schema changes work with the release still running (§10) | Expand, migrate, then contract ([migrations](#migrations)) |

Contents: [pool and session limits](#pool-and-session-limits) · [transactions](#transactions) · [queries](#queries) · [concurrency control](#concurrency-control) · [schema](#schema) · [row-level security](#row-level-security-as-a-backstop) · [migrations](#migrations)

## Pool and session limits

Opening a pool, running a transaction and classifying driver errors are the same in every PostgreSQL service, so they are in `example/orders/pkg/pgdb`. The adapter in `internal/adapter/outbound/postgres` holds only this service's queries. The snippets below that are not from the example use short names (`inTx`, `classify`) for `pgdb.InTx` and `pgdb.Classify`.

`example/orders/pkg/pgdb/pool.go`

```go
// NewPool opens a connection pool and checks that the database answers with
// the limits in force. A zero MaxConns keeps pgx's default.
func NewPool(ctx context.Context, o Options) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(o.URL.Reveal())
	if err != nil {
		return nil, fmt.Errorf("parse DB_URL: %w", err) // pgx redacts the password
	}
	if o.MaxConns > 0 {
		pcfg.MaxConns = o.MaxConns
	}
	pcfg.ConnConfig.ConnectTimeout = o.ConnectTimeout
	params := pcfg.ConnConfig.RuntimeParams
	params["statement_timeout"] = strconv.FormatInt(o.StatementTimeout.Milliseconds(), 10)
	params["lock_timeout"] = strconv.FormatInt(o.LockTimeout.Milliseconds(), 10)
	params["idle_in_transaction_session_timeout"] = strconv.FormatInt(o.IdleInTxTimeout.Milliseconds(), 10)

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	checkCtx, cancel := context.WithTimeout(ctx, o.ConnectTimeout)
	defer cancel()
	var limited bool
	if err := pool.QueryRow(checkCtx, limitsInForce).Scan(&limited); err != nil {
		pool.Close()
		return nil, fmt.Errorf("reach database: %w", err)
	}
	if !limited {
		pool.Close()
		return nil, errors.New(
			"database session limits are not in force: behind a pooler, set them on the database role",
		)
	}
	return pool, nil
}
// ...
// limitsInForce checks the session limits instead of trusting that they
// were sent: a pooler such as PgBouncer may drop startup parameters.
const limitsInForce = `
SELECT current_setting('statement_timeout') <> '0'
   AND current_setting('lock_timeout') <> '0'
   AND current_setting('idle_in_transaction_session_timeout') <> '0'`
```

- Every connection carries a statement timeout, a lock timeout and an idle-in-transaction timeout, so a stuck lock or a slow query cannot hold a request forever. Keep lock < statement < call budget (configuration validation checks this).
- Startup checks that the limits are in force, not just that they were sent.
- PgBouncer rejects startup parameters it does not know, and silently drops the ones listed in `ignore_startup_parameters`. Behind it, set the limits on the database role and list the three parameters in `ignore_startup_parameters`:

```sql
ALTER ROLE orders_app SET statement_timeout = '5s';
ALTER ROLE orders_app SET lock_timeout = '2s';
ALTER ROLE orders_app SET idle_in_transaction_session_timeout = '30s';
```

- PgBouncer in transaction mode also breaks session state: a `SET` lasts only until the server connection moves to another client. Use `SET LOCAL` or `set_config(..., true)` inside the transaction. pgx caches prepared statements by default, which needs PgBouncer 1.21 or newer with `max_prepared_statements` set. Otherwise set `pcfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec`.
- Size `MaxConns` when the service has a stated load. pgx's default is the number of CPUs, at least 4, and it caps how many statements a replica runs at once: a request that finds no free connection waits inside its own deadline. A pool needs about the replica's peak rate times the time a connection is held per request, with headroom, and the pools of all replicas together stay below `max_connections` less what migrations, jobs and operators use. Without a stated load, keep the default.
- The application closes the pool only after every server has drained.

## Transactions

`example/orders/pkg/pgdb/tx.go`

```go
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
// ...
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
// ...
// rollback gets its own short budget, because ctx may already be canceled.
func rollback(ctx context.Context, tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	err := tx.Rollback(ctx)
	if err != nil && !errors.Is(err, pgx.ErrTxClosed) && !tx.Conn().IsClosed() {
		slog.WarnContext(ctx, "rollback failed", "error", err)
	}
}
// ...
// rolledBack reports whether PostgreSQL aborted the transaction for a
// serialization failure (40001) or a deadlock (40P01). Only those are known
// to have committed nothing, so only those are safe to run again.
func rolledBack(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "40P01")
}
// ...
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
```

- One public repository method owns each transaction. Private helpers take `pgx.Tx`. Use the pool directly for independent single statements.
- Roll back in a `defer`, so failures and panics both end the transaction, with its own short budget because ctx may already be canceled. Ignore only the errors that mean the transaction is already closed. Always check the commit error.
- Retry only transactions that PostgreSQL rolled back (`40001` serialization failure, `40P01` deadlock): from the beginning, at most three attempts in total, with jittered, context-aware waits. The callback must have no effects outside the transaction. After the last attempt, report a Conflict.
- Never retry a commit whose outcome is unknown, such as a connection lost during `COMMIT`. Resolve it by the operation's identity: the client's retry with the same idempotency key finds either the recorded result or nothing.
- Classify what callers can act on and leave the rest internal. A database that is down, restarting, failing over or out of connections is Unavailable, so callers retry with backoff instead of reading a server bug: `pgconn.SafeToRetry` alone misses a connection that could not be made, and the codes above come during a restart. `TestUnreachableDatabaseIsUnavailable` checks it without a server. A failed password stays internal, because retrying does not fix it.
- Map constraint violations by constraint name, so renaming a column cannot change the meaning:

```go
var pgErr *pgconn.PgError
if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "orders_external_ref_key" {
	return domain.ErrDuplicateExternalRef
}
```

## Queries

`example/orders/internal/adapter/outbound/postgres/order.go`

```go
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
// ...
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
// ...
	// One statement for all items; position keeps the request's order.
	if _, err := tx.Exec(ctx, `
		INSERT INTO order_items (tenant_id, order_id, position, sku, quantity)
		SELECT $1, $2, t.position, t.sku, t.quantity
		  FROM unnest($3::text[], $4::integer[]) WITH ORDINALITY AS t(sku, quantity, position)`,
		o.TenantID(), o.ID(), skus, quantities); err != nil {
		return fmt.Errorf("insert order items: %w", err)
	}
// ...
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
```

- Name columns explicitly and bind every value. Build any dynamic identifier, such as a sort column, from a fixed allowlist, never from input.
- Read an aggregate in one statement, as `selectOrder` does. Under READ COMMITTED each statement takes its own snapshot, so two SELECTs in one transaction can see different commits: a transaction alone is not a consistent view.
- A `FOR UPDATE` statement that waited for its lock returns the newest version of the locked row, but reads its other tables as of its start. `selectOrder` with `FOR UPDATE OF o` can pair a new order row with older items, which is safe only because items never change after insert. When child rows can change, lock the root, then read them in a later statement, which sees everything committed before it.
- Scope every lookup by tenant and owner. Outside the scope, the row does not exist.
- Lock the rows a decision depends on (`FOR UPDATE OF o` locks only the order row), then decide, write and commit in the same transaction.
- Insert many rows in one statement (`unnest`, `COPY`), not one statement per row.
- Always `defer rows.Close()` and check `rows.Err()`, or use `pgx.CollectRows`.
- `now()` is the transaction's start time. Use `clock_timestamp()` where elapsed time within a transaction matters. Use one clock per decision.

## Concurrency control

READ COMMITTED is the default: each statement sees what was committed before it started. For each invariant, choose how a read-then-write stays correct, and write the choice down next to the repository.

| The decision depends on | Use | Expect |
|---|---|---|
| One row: a status transition, a counter, a balance | One conditional statement: `UPDATE ... WHERE id = $1 AND status = $2`, or `... AND balance >= $1`. Zero affected rows means the guard failed. | nothing to retry |
| An aggregate with a root row | Every writer locks the root first (`FOR UPDATE`), then reads and writes the rest in later statements, as `UpdateOrder` does. | `40P01` if lock order varies |
| Several reads that must agree, with no writes | REPEATABLE READ, `READ ONLY`: one snapshot for the whole transaction. | it never fails with `40001` |
| A set of rows that no single row lock covers: no overlapping bookings, at most N active orders | A constraint, if one expresses it (unique, partial unique, exclusion). Otherwise lock a row that stands for the set, or run every writer at SERIALIZABLE. | `40001` at SERIALIZABLE |

- **Optimistic** writes carry the expected state in the statement, as above, or a version column. Use a monotonically increasing version if a status can return to an earlier value. Versions suit low contention, and locks suit coordinated changes across hot rows.
- REPEATABLE READ does not prevent write skew. Two transactions can each check that a set is empty, each insert into it and both commit, at READ COMMITTED and at REPEATABLE READ alike. A REPEATABLE READ transaction that writes a row changed since its snapshot fails with `40001`.
- SERIALIZABLE protects an invariant only if every transaction that writes it runs SERIALIZABLE. If one writer runs at READ COMMITTED, both inserts commit. A long read-only report at SERIALIZABLE uses `READ ONLY DEFERRABLE`, which waits for a safe snapshot and then cannot fail.
- `pgdb.InTx` opens READ COMMITTED and retries `40001` and `40P01`. A repository that needs another level opens its transaction with that `IsoLevel` and keeps the retry. The work inside runs again on a retry, so it must have no other effects.
- Lock several rows in a deterministic order. Within a table, sort by key. Across tables, follow one service-wide order, parent before child (`orders` before `order_items`).
- A row that every write updates, such as a global revision or sequence counter, serializes the writes of every replica: its ceiling is about one write per lock hold, commit included, and more replicas do not raise it. Lock it last in every transaction that updates it, which keeps the hold short, and measure the ceiling when the design depends on one ([testing](testing.md#load-and-latency-targets)).
- Change counters and balances with relative updates, and guard limits in the same statement: `UPDATE accounts SET balance = balance - $1 WHERE id = $2 AND balance >= $1`. Check for overflow.
- Enforce uniqueness with a unique index and map its violation to a domain error. Get-or-create is `INSERT ... ON CONFLICT DO NOTHING RETURNING id` and then, if no row came back, a separate `SELECT`.
- Values read outside the transaction may only inform decisions that bind nothing. Recheck invariants inside the transaction for new work.
- Never hold a lock or an open transaction during a remote call. Persist the intent and use an outbox or a reconciled workflow ([service-types](service-types.md)).

## Schema

`example/orders/migrations/postgres/000001_create_orders.up.sql`

```sql
-- Orders are tenant-owned: tenant_id leads every key, and child rows
-- reference the parent through (tenant_id, order_id), so an item can never
-- point at another tenant's order.
CREATE TABLE orders (
    tenant_id   text        NOT NULL,
    id          text        NOT NULL,
    customer_id text        NOT NULL,
    status      text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT orders_pk PRIMARY KEY (tenant_id, id),
    CONSTRAINT orders_status_check CHECK (status IN ('PLACED', 'PAID', 'CANCELLED'))
);

CREATE TABLE order_items (
    tenant_id text    NOT NULL,
    order_id  text    NOT NULL,
    position  integer NOT NULL,
    sku       text    NOT NULL,
    quantity  integer NOT NULL,
    CONSTRAINT order_items_pk PRIMARY KEY (tenant_id, order_id, position),
    CONSTRAINT order_items_order_fk FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    CONSTRAINT order_items_quantity_check CHECK (quantity > 0)
);
-- ...
```

- Tenant-owned tables include `tenant_id`, which leads their keys. References carry it too, so the database itself rejects a cross-tenant reference. A test proves it.
- Name every constraint, so errors can be mapped by name. Express rules as `NOT NULL`, `CHECK`, unique and foreign key constraints where they fit. Cross-row invariants need transactional logic.
- Store instants as `timestamptz`, civil dates as `date`, and recurring local schedules as wall time plus an IANA zone and a daylight-saving policy. Track creation and modification times on mutable rows.
- Index foreign keys and frequent predicates, guided by query plans. Keep history append-only where audits need it. Use a partial unique index for soft deletes only when the business allows reuse.
- Never create a database dependency on another service's tables. Use that service's API or a local projection that you maintain.

## Row-level security as a backstop

MAY add row-level security so that a query that forgets its tenant predicate returns nothing instead of another tenant's rows. Queries keep their predicates: the policy is the second line of defense.

```sql
ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE orders FORCE ROW LEVEL SECURITY; -- applies to the table owner too
CREATE POLICY orders_tenant_isolation ON orders
    USING (tenant_id = current_setting('app.tenant_id', true));
```

Set the tenant as the first statement of each transaction. `set_config(..., true)` lasts until the transaction ends, so it is safe behind a transaction-pooling proxy:

```go
if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
	return fmt.Errorf("set tenant: %w", err)
}
```

- With no tenant set, the policy matches no rows, and writes for another tenant fail.
- Superusers and roles with `BYPASSRLS` ignore every policy, forced or not. The service's role must have neither: check it in a test or at startup with `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`, which must return false.
- Add the policy to every tenant-owned table, `idempotency_keys` included.

## Migrations

- Use one migration tool and follow its file conventions. The example uses golang-migrate names (`000001_create_orders.up.sql` and `.down.sql`).
- Never change a migration that has been applied anywhere. Fix forward with a new one.
- Keep fixtures and seed data out of the migrations directory.
- Every migration works with the release still running: expand the schema compatibly, deploy code that handles both shapes, backfill in bounded resumable batches, verify, and only then contract in a later release. [operations](../operations.md) has the release side.
- Avoid long locks on large tables. Use `CREATE INDEX CONCURRENTLY`, which cannot run inside a transaction. Add constraints as `NOT VALID` and `VALIDATE CONSTRAINT` them separately. Set a short `lock_timeout` for DDL. Avoid changes that rewrite the table.
- Write `.down.sql` files for local development and tests. In production, recover forward.

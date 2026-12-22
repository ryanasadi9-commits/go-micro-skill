# Retry safety and idempotency

Clients, proxies and queues retry. A write that is not safe to repeat must say how it deduplicates, including when the response is lost after a successful commit. `// ...` and `-- ...` mark omitted lines.

## Pick the mechanism per operation

| Operation | Mechanism | Required evidence |
|---|---|---|
| Pure read or computation | No key | No hidden side effects |
| Set a desired value, or delete if present | Natural idempotence, when the contract allows it | Repeating cannot duplicate events, charges or other effects, and cannot overwrite a newer intent |
| Create, debit or trigger an action | Client idempotency key, scoped, or a durable business operation ID | One committed effect per intent and a defined replay result |
| Consume an event or run a scheduled occurrence | Stable event ID, or job plus scheduled occurrence | Deduplication committed with the local effect |
| Call an external system | Stable provider reference, durable intent and reconciliation | An ambiguous response cannot cause an unchecked duplicate |

A version precondition prevents stale updates, but it does not reproduce an earlier success. When the API promises exact replay, store the result. If an external effect can be neither deduplicated nor reconciled, stop automatic retries on ambiguous outcomes and surface the operation for review.

A provider's idempotency key settles an ambiguous call only where the provider honors it: in calls to that provider, and within its documented window. Record when the first attempt began and where it went, durably and before the call, and check both before every retry. Outside them, a retry can repeat the effect, so stop and surface the operation for review. Delay comes from anywhere, such as downtime, an outage longer than the retries, a late republish or a manual recovery, so check the time itself and not only the retry budget.

`example/notifications` combines the last two rows. The event ID keys a claim and a record in the service's own store, and the same key goes to the mail provider as its idempotency key, which settles an ambiguous send. The store also keeps each delivery's first send, and a repeat to another provider or after the window is dead-lettered as `OUTCOME_UNKNOWN` instead of sent ([service-types](service-types.md#event-driven-consumers-and-workers)).

## The guarantee in any store

Whatever the store, a keyed write promises:

1. **Scope.** The key belongs to the tenant, the caller and the operation, so the same key from another caller is a different key.
2. **One unit.** The claim, the effect and the stored result commit together or not at all, so a crash leaves all of them or none.
3. **Claim first.** The claim comes before reading mutable state or applying business rules, so a replay returns the recorded result.
4. **Same request.** A fingerprint of the business fields detects a key reused for a different request.
5. **Concurrent duplicates.** One attempt proceeds. The others wait for its result or fail with Conflict.
6. **Failure records nothing.** A rejected or failed attempt leaves the key unused.
7. **Retention.** Keys outlive the longest retry or redelivery window.

How the store provides the second and fifth promises decides the design:

| Store | Claim, effect and result in one unit |
|---|---|
| Relational | An insert into a keys table, in the transaction of the effect ([below](#keyed-writes-in-postgresql)) |
| Document store | The key and the result inside the aggregate's document, with a unique index on tenant and key, when the effect is that one document; otherwise a multi-document transaction |
| DynamoDB | `TransactWriteItems`: a put of the key item conditioned on `attribute_not_exists`, together with the effect's items |
| Cassandra | A lightweight transaction on a key row in the effect's partition. Without a shared partition there is no single unit. |
| A key-value store without transactions, such as Redis or NATS KV | None. Claim with an expiring lease, do the work, then record the result. The effect must deduplicate where it lands, with a provider's key or a conditional write, because a crash between the steps repeats it. |

When the claim and the effect cannot share a unit, say so. The guarantee becomes one attempt at a time, plus an effect deduplicated where it lands, which is what `example/notifications` provides. The rest of this page is the PostgreSQL implementation from `example/orders`.

## Keyed writes in PostgreSQL

### 1. Scope the key and fingerprint the request

The service builds both from the request itself, before calling the repository.

`example/orders/internal/service/order.go`

```go
// placeOrderKey scopes the client's key to the tenant, operation and
// customer, and fingerprints every business field of the request in a fixed
// order. It reads the request, not a validated order, because it is needed
// before the rules run, and it leaves out generated values such as the ID.
// Items keep the request's order; sort them first if order does not matter
// to the business.
func placeOrderKey(cmd commands.PlaceOrderCommand) repository.IdempotencyKey {
	parts := make([]string, 0, 2*len(cmd.Items))
	for _, it := range cmd.Items {
		parts = append(parts, it.SKU, strconv.Itoa(int(it.Quantity)))
	}
	return repository.IdempotencyKey{
		Scoped:      digest(cmd.TenantID, "PlaceOrder", cmd.CustomerID, cmd.IdempotencyKey),
		Fingerprint: digest(parts...),
	}
}
```

- Scope the client's key by tenant, operation and principal, plus the subject for delegated actions. Two customers can then use the same key without colliding, and nobody can read another principal's stored result.
- `digest` length-prefixes every part ([service-template](service-template.md)), so values that contain the separator cannot collide.
- The fingerprint covers every business field in a canonical order: the target, amounts and units, presence, and any ordering that matters. It excludes generated IDs, correlation IDs and server timestamps. Keep the algorithm stable for as long as keys are retained.
- Before the claim, check only what every release accepts: the caller, the key (1 to 128 bytes here) and the form of identifiers such as an order ID. These checks are part of the contract. You may relax them, but never tighten them while stored keys can still be replayed. Business rules, which a later release may change, run after the claim (step 3).

### 2. Claim the key before reading mutable state

The key table and its statements are the same in any service, so they are in `example/orders/pkg/idempotency`. The repository calls them inside its transaction and reports a reused key as the domain's `IDEMPOTENCY_KEY_REUSED`.

`example/orders/pkg/idempotency/idempotency.go`

```go
type Key struct {
	TenantID    string
	Scoped      string // the caller's key within its scope, such as the operation and the customer
	Fingerprint string // a digest of the request, to tell a retry from a reuse
}
// ...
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
```

- The claim comes first in the transaction, before any read of state that can change, such as the current status, stock or balance. A replay must return the recorded result even when that state, or the rules, no longer allow the operation.
- Under READ COMMITTED, the conflicting insert waits for the other transaction and then sees nothing. Read the committed row with a separate statement, which takes a new snapshot.
- A different fingerprint means the client reused the key for another request: `IDEMPOTENCY_KEY_REUSED`. A missing row or a missing result is an unresolved state. Never proceed as the owner without a successful claim.
- A concurrent request with the same key waits for the first, at most `lock_timeout`. It then replays the first one's result, or claims the key if the first rolled back. If the wait times out it gets Conflict (gRPC Aborted, HTTP 409) and can retry with the same key.
- Authorization ran before the repository call, on this request. The stored result is returned only to a caller who passed the same checks, under the same scope.

### 3. Apply the rules, do the work and record the outcome in one transaction

The service hands the business rules to the repository as a function, which runs only after a successful claim:

`example/orders/internal/service/order.go`

```go
	out, err := s.repo.PlaceOrder(ctx, cmd.TenantID, placeOrderKey(cmd), func() (*domain.Order, error) {
		return domain.NewOrder(
			s.newID(),
			domain.Owner{TenantID: cmd.TenantID, CustomerID: cmd.CustomerID},
			toDomainItems(cmd.Items),
		)
	})
```

`example/orders/internal/adapter/outbound/postgres/order.go`

```go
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
```

`example/orders/pkg/idempotency/idempotency.go`

```go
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
```

- A replay never runs the rules, so a release that tightens one cannot break the retry of a request an earlier release accepted. An order for 8,000 units, accepted under a 10,000 limit, still replays after the limit drops to 5,000. Running `NewOrder` before the claim would answer that retry with `INVALID_QUANTITY`, although the order exists.
- After a successful claim, load the authoritative state under a lock, apply the domain rule, write the effects and record the result, all in one transaction. `UpdateOrder` runs the caller's rule after the claim and the row lock ([postgres](postgres.md)).
- The rule functions are pure: `pgdb.InTx` may call them again when it retries the transaction, and they have no other effects. Here `create` takes a new ID on each call, which the fingerprint leaves out.
- The price is that a request the rules reject costs a transaction. The contract checks before the claim still turn away malformed requests without one.
- Store the minimum the response needs: here the order ID and its status at the time. Never store more than the caller may see.
- Report success only after the commit. This synchronous design never commits a claim without its result.
- Any failure rolls the claim back with everything else, so the client may retry with the same key. That includes a rejected change such as an invalid transition. Recording final rejections instead is a valid contract; if you choose it, document it.

### 4. Replays, retention and long-running work

`example/orders/migrations/postgres/000001_create_orders.up.sql`

```sql
-- One row per claimed idempotency key. result is set in the same
-- transaction as the work it records.
CREATE TABLE idempotency_keys (
    tenant_id   text        NOT NULL,
    scoped_key  text        NOT NULL,
    fingerprint text        NOT NULL,
    result      jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT idempotency_keys_pk PRIMARY KEY (tenant_id, scoped_key)
);

-- Supports deleting keys older than the retry window in bounded batches.
CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);
```

- Document which response fields replay exactly and which are fresh on each call. Here the order ID and the original status replay, and the response metadata is new.
- Keep keys for longer than the longest client retry or redelivery window (`IDEMPOTENCY_RETENTION`, 7 days here), then delete them, or the table grows without limit. Delete in bounded batches, repeating until a batch comes back short, from a job that one replica claims ([scaling](scaling.md#jobs-and-schedulers)):

`example/orders/pkg/idempotency/idempotency.go`

```go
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
```

- Cleanup never removes a claim in flight, because uncommitted rows are invisible to it. A key deleted between a claim's insert and its read surfaces as Conflict, and the client retries.
- Effects that must never repeat, such as a payment for an invoice, also get a durable business uniqueness constraint. Keys expire; that constraint does not.
- For work that outlives a request, commit an operation ID and a pending state together with a durable work record. Duplicate calls return that operation ID, and the work moves to a final status with a compare-and-set.

## Acceptance example

`CancelOrder` commits, but the response is lost. The client retries with the same key:

- The replay returns the original result, `CANCELLED`, even though cancelling is no longer allowed. The rule does not run again ("an update replays after the order changed").
- The same holds when a release has tightened a rule since: a placed order replays although today's limits would reject it ("a replay returns the recorded outcome without running the rules", and `TestReplaySurvivesATighterRule` in the service tests).
- The same key with a different request fails with `IDEMPOTENCY_KEY_REUSED` ("a key reused for a different request is refused").
- Concurrent identical requests produce one order ("concurrent attempts with one key create one order"). A request that waits too long on an unfinished claim fails with Conflict (`TestWaitingOnAnUnfinishedClaimTimesOutAsConflict`).
- A rejected request or change records nothing: a retry runs the rules again, and the key stays usable ("a rejected request or change records nothing").
- Another customer or tenant using the same key sees nothing of the first one's result, because the key is scoped and every call is authorized ("orders are visible only to their owner").

The quoted names are subtests of the port's contract suite, `example/orders/internal/port/outbound/repository/repositorytest/contract.go`, which the PostgreSQL adapter and the in-memory repository both run. The PostgreSQL-only tests are in `example/orders/internal/adapter/outbound/postgres/test/postgres_test.go`, those of the key table and its cleanup in `example/orders/pkg/idempotency/test`, and the service tests in `example/orders/internal/service/test/order_test.go`.

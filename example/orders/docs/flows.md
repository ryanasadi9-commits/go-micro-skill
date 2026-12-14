# Orders: business flows

Each use case from the caller's request to its outcome: the decisions, the state that changes, what commits together, and what happens when something fails on the way. HTTP and gRPC run the same flow; only the entry and the error format differ ([api.md](api.md#errors)).

## PlaceOrder

A customer with `orders.place` creates an order. The key claim, the rules, the order and the recorded outcome form one PostgreSQL transaction, so a request either does all of it or none.

```mermaid
sequenceDiagram
    autonumber
    actor C as Caller
    participant A as Inbound adapter
    participant S as OrderService
    participant R as Repository (PostgreSQL)
    C->>A: POST /v1/orders with Idempotency-Key and items
    A->>A: verify the token, require orders.place
    A->>S: PlaceOrder(tenant, customer, items, key)
    S->>S: check the key length, build scoped key and fingerprint
    S->>R: PlaceOrder(key, create)
    R->>R: BEGIN, claim the key
    alt the key holds an outcome with this fingerprint
        R-->>S: the recorded outcome (a replay)
    else the key holds another fingerprint
        R-->>S: IDEMPOTENCY_KEY_REUSED
    else the key is new
        R->>S: create()
        S->>S: domain.NewOrder checks items, SKUs, quantities
        alt a rule fails
            S-->>R: INVALID_ITEM_COUNT, INVALID_SKU or INVALID_QUANTITY
            R->>R: ROLLBACK, the key stays unused
        else the rules pass
            R->>R: insert order and items, record outcome, COMMIT
        end
    end
    R-->>S: outcome or error
    S-->>A: PlaceOrderResult or error
    A-->>C: 201 with order_id and status, or the error
```

1. The inbound adapter verifies the token and the permission before the use case runs, and over HTTP before it reads the body. The tenant and the customer come from the token.
2. The service rejects a missing or oversized key, then derives the scoped key (tenant, `PlaceOrder`, customer, key) and the fingerprint (each SKU and quantity, in order).
3. The repository claims the key first. A key that already holds an outcome ends the flow there: a replay returns that outcome without running the rules, so it succeeds even if the rules have changed since.
4. Only a new key runs `domain.NewOrder`. A broken rule rolls the transaction back, claim included, so the caller can fix the request and send it again with the same key.
5. The order, its items and the outcome commit together. The response is the outcome.

**Failures and recovery**

| What happens | The caller sees | State afterwards | Recovery |
|---|---|---|---|
| Another request with the same key is still running | it waits up to `DB_LOCK_TIMEOUT`, then gets the other's outcome, or `CONCURRENT_UPDATE` | at most one order | retry with the same key |
| The database is down or a statement passes `DB_STATEMENT_TIMEOUT` | `UNAVAILABLE` | nothing committed | retry later with the same key |
| PostgreSQL aborts the transaction for a serialization failure or a deadlock | nothing, if one of three attempts succeeds; otherwise `CONCURRENT_UPDATE` | at most one order | retry with the same key |
| The request deadline passes, or the response is lost | 504 or no response | unknown: committed or not | retry with the same key, which returns the outcome if it committed |
| The process dies mid-request | no response | PostgreSQL rolls back an uncommitted transaction | retry with the same key |

## CancelOrder

A customer with `orders.cancel` moves one of their PLACED orders to CANCELLED. The claim, the row lock, the status rule, the update and the outcome form one transaction.

```mermaid
sequenceDiagram
    autonumber
    actor C as Caller
    participant A as Inbound adapter
    participant S as OrderService
    participant R as Repository (PostgreSQL)
    C->>A: POST /v1/orders/{id}/cancel with Idempotency-Key
    A->>A: verify the token, require orders.cancel
    A->>S: CancelOrder(tenant, customer, order ID, key)
    S->>S: check the key and the order ID form
    S->>R: UpdateOrder(key, order ref, update)
    R->>R: BEGIN, claim the key
    alt the key holds an outcome with this fingerprint
        R-->>S: the recorded outcome (a replay)
    else the key holds another fingerprint
        R-->>S: IDEMPOTENCY_KEY_REUSED
    else the key is new
        R->>R: lock the order row of this tenant and customer
        alt no such order for this customer
            R->>R: ROLLBACK
            R-->>S: ORDER_NOT_FOUND
        else the order exists
            R->>S: update(order)
            S->>S: order.MoveTo(CANCELLED)
            alt the status is not PLACED
                S-->>R: INVALID_STATUS_TRANSITION
                R->>R: ROLLBACK, the key stays unused
            else the order was PLACED
                R->>R: save the status, record outcome, COMMIT
            end
        end
    end
    R-->>S: outcome or error
    S-->>A: CancelOrderResult or error
    A-->>C: 200 with order_id and status, or the error
```

- The fingerprint is the order ID, so the same key for another order is a reused key.
- The status rule runs after the claim: a replay returns CANCELLED even though the order is no longer PLACED.
- The row lock serializes concurrent changes of one order. A second cancel with another key waits for the first, then fails with `INVALID_STATUS_TRANSITION`.
- Failures, lost responses and recovery are those of [PlaceOrder](#placeorder). Retrying with the same key is always safe.

## GetOrder

A customer with `orders.read` reads one of their orders. It takes the common path, so it has no diagram: the adapter verifies the token and the permission, the service checks the form of the order ID, and the repository reads the order and its items in one statement scoped to the tenant and the customer. It changes nothing, so any failure can be retried.

- An order of another customer reads as not found, so IDs cannot be probed.
- A malformed row becomes a 500 with the reason `CORRUPT_ORDER` in the log, never a response built from bad data. [operations.md](operations.md#internal-reasons) says what to do.

## Order lifecycle

```mermaid
stateDiagram-v2
    [*] --> PLACED: PlaceOrder
    PLACED --> CANCELLED: CancelOrder
    PLACED --> PAID: no operation yet
    CANCELLED --> [*]
    PAID --> [*]
```

- `domain.OrderStatus.CanMoveTo` is the authoritative list of changes, and a test compares it with this diagram.
- CANCELLED and PAID are final.
- **Limitation:** the domain allows PLACED to PAID, but no use case sets PAID yet. [maintenance.md](maintenance.md#worked-example-mark-an-order-paid) shows how to add one.

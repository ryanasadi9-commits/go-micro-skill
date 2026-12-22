# 0001: PostgreSQL holds orders and idempotency keys

**Status:** accepted

## Context

Place and Cancel must take effect at most once per idempotency key, even when a client retries after a lost response or sends two copies at once. The key, the change and the recorded outcome therefore have to commit together: if the order could commit without its key, a retry would place a second order, and if the key could commit without the order, a retry would replay an order that does not exist.

## Decision

Orders, their items and the idempotency keys live in one PostgreSQL database. A keyed write runs as one READ COMMITTED transaction that claims the key with `INSERT ... ON CONFLICT DO NOTHING`, applies the change under a row lock and records the outcome. Every session carries a statement, lock and idle-in-transaction timeout.

## Consequences

- A retry can never duplicate a change, and two concurrent requests with one key wait for each other instead of racing.
- The key table gets a row per keyed request, so a periodic job deletes old keys, and a retry is safe only within that window ([operations](../operations.md#idempotency-key-retention)).
- Tests need a real PostgreSQL. `repositorytest.OrderRepository` states the guarantee as a suite, and the in-memory `Memory` passes it for tests that need no database.

## What would change it

A store that can commit the key and the change atomically, such as a key-value store with conditional multi-key writes, can replace PostgreSQL behind the same port, provided it passes the contract suite. A key store separate from the orders store cannot: it reopens the gap between the key and the change.

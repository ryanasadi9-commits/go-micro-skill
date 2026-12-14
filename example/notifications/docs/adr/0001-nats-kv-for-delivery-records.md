# 0001: A NATS key-value bucket holds the delivery records

**Status:** accepted

## Context

A notification must not be sent twice, although the broker redelivers events and producers republish them. Each delivery needs a claim, so that two workers never send at once, and a record, so that every later copy of the event finds that it was sent. A claim must end by itself when its worker dies, but what it knew must not: whether a send may already have reached the provider, and when. Nothing ever queries the records: they are read by key, once per event.

## Decision

Claims and records live in a NATS JetStream key-value bucket that the service owns. A claim is a key created with a TTL of `DELIVERY_LEASE`, which fails if the key exists; completing it replaces it with a record, only if the claim is still the key's current revision. The first claim also creates a second key, without a TTL of its own, that keeps the delivery's first send: when it began and through which provider. The bucket's TTL, `DELIVERY_RETAIN`, ends the records and the first sends.

## Consequences

- The service needs no database: the broker it already depends on stores the records, replicated.
- A record lasts `DELIVERY_RETAIN`, 7 days by default. A producer that republishes later sends again.
- The bucket cannot answer questions such as "what did tenant A receive this week". The provider's logs can.
- Tests run an embedded NATS server. `repositorytest.DeliveryRepository` states the guarantees as a suite, and the in-memory `Memory` passes it for tests that need no broker.

## Alternatives

- **PostgreSQL**, with a unique key and a lease column: rejected, because it adds a database to run for data that nothing queries, while the broker already offers a replicated store with conditional writes.
- **The provider's idempotency key alone:** rejected, because the provider forgets a key after 24 hours, and producers may republish later than that.
- **The first send in the claim's own key:** rejected, because the lease's TTL would delete it with the claim when a worker dies, which is exactly when the outcome is unknown.

## What would change it

A need to query the records, or a retention longer than the bucket can hold, would move them to a database behind the same port, provided it passes the contract suite.

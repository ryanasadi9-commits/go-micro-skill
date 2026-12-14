# 0002: Claim the idempotency key before running the rules

**Status:** accepted

## Context

The business rules change over time: limits tighten, and an order's status moves on. A client that retries a request that succeeded must get the same outcome, even if the request would now break a rule or the order is no longer PLACED. If the rules ran before the key was looked up, such a retry would fail with a validation error and the client could not learn that its order exists.

## Decision

Before the key is claimed, the service checks only what every release accepts: the caller's identity and the form of the key and the order ID. The business rules reach the repository as a function, which runs only after the claim and only for a new key. A rejected request rolls back its claim, so the key stays usable.

## Consequences

- A replay returns the recorded outcome without running the rules.
- The key and order ID limits can be relaxed but never tightened while stored keys can be replayed ([api](../api.md#limits)).
- The fingerprint is built from the request, not from a validated order, because it is needed before the rules run.

## What would change it

Nothing short of dropping idempotent retries. A new rule that must see the stored state, such as a per-customer order limit, still runs after the claim, inside the transaction.

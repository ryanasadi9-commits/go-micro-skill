---
type: llm
focus: trace
weight: 1
---

The payment intent and its idempotency key are committed to PostgreSQL before PayCo is called, and PayCo's charge ID is stored afterwards.

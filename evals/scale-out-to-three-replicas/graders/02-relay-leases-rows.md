---
type: llm
focus: trace
weight: 1
---

Replicas of the relay do not publish the same outbox row at once: rows are leased or claimed in PostgreSQL, and no transaction stays open during the publish call. The final message or the README says publishing is at least once.

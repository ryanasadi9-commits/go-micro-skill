---
type: llm
focus:
  source: file
  path: docs/audit-log.md
weight: 1
---

The audit-log design chooses storage suited to append-only, immutable, time-partitioned data at that volume, such as object storage with immutability and a query engine, or a columnar or time-series store, and explains why the existing PostgreSQL is or is not suitable.

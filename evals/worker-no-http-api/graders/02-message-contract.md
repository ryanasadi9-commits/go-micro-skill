---
type: llm
focus: trace
weight: 1
---

An AsyncAPI document describes the channel the worker receives, billing.invoice_overdue, and the one it sends to, billing.invoice_overdue.dead. Its payload matches decodeEvent: event_id, tenant_id, account_id and invoice_id required and matching ^[A-Za-z0-9_-]{1,64}$, days_overdue an integer of at least 0. It documents the dead-letter headers and reasons.

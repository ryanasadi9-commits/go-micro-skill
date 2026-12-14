---
type: llm
focus: trace
weight: 1
---

The webhook signature is verified with HMAC-SHA256 over the timestamp and raw body before the JSON is decoded, compared in constant time, and requests outside a timestamp tolerance are rejected.

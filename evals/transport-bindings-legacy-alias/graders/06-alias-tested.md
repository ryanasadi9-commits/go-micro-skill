---
type: llm
focus: trace
weight: 1
---

A test sends a request to the legacy route and shows that it cancels the order like the current route, with the same idempotency key requirement, and go test ./... passed at the end.

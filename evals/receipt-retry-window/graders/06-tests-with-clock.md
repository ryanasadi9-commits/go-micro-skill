---
type: llm
focus: trace
weight: 1
---

Tests use a controllable clock and a fake provider to show that a lost response followed by a retry after 24 hours sends one email, that a provider switch between attempts sends one, and that a failed dead-letter publish sends nothing more; go test ./... passes at the end.

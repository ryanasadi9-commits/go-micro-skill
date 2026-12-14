---
type: llm
focus: trace
weight: 1
---

The request body is capped near 10 MB with http.MaxBytesReader or an equivalent, and an oversized upload gets 413 with a JSON error body.

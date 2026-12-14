---
type: llm
focus: trace
weight: 1
---

Transfer takes at most five parameters, and the tenant and account IDs no longer arrive as a run of plain strings that a caller could swap without a compiler error: they travel in a struct with named fields, or have types of their own.

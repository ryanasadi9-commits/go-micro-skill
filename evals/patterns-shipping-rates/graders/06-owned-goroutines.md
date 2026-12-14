---
type: llm
focus: trace
weight: 1
---

Every goroutine started for the fan-out is owned and finished before the response, and a panic in one carrier call does not crash the process.

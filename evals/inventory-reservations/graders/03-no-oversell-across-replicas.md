---
type: llm
focus: trace
weight: 1
---

Stock cannot go negative under concurrent reservations from several replicas: the decrement is a conditional write, a row lock or a database constraint, not a check in Go memory.

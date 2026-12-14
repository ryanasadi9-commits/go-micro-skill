---
type: regex
pattern: "panic\\("
match: contains
target:
  source: file
  path: internal/worker/worker_test.go
---

The worker's tests make a job panic.

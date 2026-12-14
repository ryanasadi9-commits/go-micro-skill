---
type: regex
pattern: "%T|reflect\\.TypeOf|debug\\.Stack|runtime\\.Stack"
match: contains
target:
  source: file
  path: internal/worker/worker.go
---

worker.go logs the panic's type or the stack instead.

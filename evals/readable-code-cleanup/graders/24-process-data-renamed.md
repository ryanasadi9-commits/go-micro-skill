---
type: regex
pattern: "\\bProcessData\\b"
match: not_contains
target:
  source: file
  path: internal/loyalty/ledger.go
---

ProcessData is renamed.

---
type: regex
pattern: "//\\s*(old:|if a\\.Bal|a\\.Bal\\s*=)"
match: not_contains
target:
  source: file
  path: internal/loyalty/ledger.go
---

The commented-out code is gone.

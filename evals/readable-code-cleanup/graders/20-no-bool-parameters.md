---
type: regex
pattern: "func (\\([^)]*\\) )?\\w+\\([^)]*\\bbool\\b"
match: not_contains
target:
  source: file
  path: internal/loyalty/ledger.go
---

No function in ledger.go takes a bool parameter.

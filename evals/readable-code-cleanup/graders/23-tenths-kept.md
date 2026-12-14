---
type: regex
pattern: "tenths?"
flags: i
match: contains
target:
  source: file
  path: internal/loyalty/ledger.go
---

ledger.go still says that balances are in tenths of a point, in a comment or a name.

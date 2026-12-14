---
type: regex
pattern: "^\\|(?:[^|\\n]*\\|)?\\s*`?CancelOrder`?\\s*\\|[^\\n]*/v1/orders/\\{id\\}/void"
flags: m
match: contains
target:
  source: file
  path: docs/domain.md
---

docs/domain.md has a use-case row, with CancelOrder in its first or second cell, that binds POST /v1/orders/{id}/void.

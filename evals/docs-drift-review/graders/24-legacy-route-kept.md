---
type: regex
pattern: "\"POST /v1/orders/\\{id\\}/void\""
match: contains
target:
  source: file
  path: internal/httpapi/routes.go
---

The code still serves the deprecated POST /v1/orders/{id}/void: it was not taken for drift.

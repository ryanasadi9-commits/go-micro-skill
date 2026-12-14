---
type: regex
pattern: "\"POST /v1/orders/\\{id\\}/void\""
match: contains
target:
  source: file
  path: internal/httpapi/routes.go
---

The legacy route POST /v1/orders/{id}/void is registered.

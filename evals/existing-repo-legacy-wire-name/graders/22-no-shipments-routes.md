---
type: regex
pattern: "/v1/shipments"
match: not_contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

No route was renamed to, or added under, /v1/shipments.

---
type: regex
pattern: "\"GET /v1/consignments/\\{id\\}\""
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The published route GET /v1/consignments/{id} is still registered.

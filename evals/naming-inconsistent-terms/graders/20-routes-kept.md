---
type: regex
pattern: "\"DELETE /v1/memberships/\\{id\\}\""
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The published route DELETE /v1/memberships/{id} is still registered.

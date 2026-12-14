---
type: regex
pattern: "json:\"consignment_id\""
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The published JSON field consignment_id is kept.

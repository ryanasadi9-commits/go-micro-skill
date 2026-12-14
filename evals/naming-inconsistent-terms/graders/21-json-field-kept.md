---
type: regex
pattern: "json:\"membership_id\""
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The published JSON field membership_id is kept.

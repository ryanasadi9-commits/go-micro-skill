---
type: regex
pattern: "maxPageSize\\s*=\\s*100\\b"
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The maximum page size is still 100.

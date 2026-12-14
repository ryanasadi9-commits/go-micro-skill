---
type: regex
pattern: "defaultPageSize\\s*=\\s*50\\b"
match: contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

defaultPageSize is 50.

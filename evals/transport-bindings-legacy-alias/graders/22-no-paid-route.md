---
type: regex
pattern: "\"[A-Z]+ /[^\"]*[Pp]aid[^\"]*\"|\"markOrderPaid\""
match: not_contains
target:
  source: file
  path: internal/httpapi/routes.go
---

The public HTTP API has no route for MarkOrderPaid.

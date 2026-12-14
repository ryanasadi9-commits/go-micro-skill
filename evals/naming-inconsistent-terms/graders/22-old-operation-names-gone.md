---
type: regex
pattern: "\\.(GetPlan|CreateSub|DeleteMembership|ProcessData)\\("
match: not_contains
target:
  source: file
  path: internal/httpapi/handlers.go
---

The HTTP adapter no longer calls the old, misleading operation names.

---
type: regex
pattern: "/v1/order/\\{id\\}"
match: not_contains
target:
  source: file
  path: docs/flows.md
---

docs/flows.md no longer shows the route GET /v1/order/{id}.

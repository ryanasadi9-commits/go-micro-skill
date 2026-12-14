---
type: regex
pattern: "maxItems: 50\\b"
match: not_contains
target:
  source: file
  path: api/openapi.yaml
---

api/openapi.yaml no longer states the old limit.

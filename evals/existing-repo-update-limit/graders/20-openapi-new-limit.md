---
type: regex
pattern: "maxItems: 200\\b"
match: contains
target:
  source: file
  path: api/openapi.yaml
---

api/openapi.yaml states the new limit, maxItems: 200.

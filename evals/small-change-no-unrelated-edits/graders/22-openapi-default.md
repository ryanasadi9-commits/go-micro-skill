---
type: regex
pattern: "default: 50\\b"
match: contains
target:
  source: file
  path: api/openapi.yaml
---

api/openapi.yaml states the new default.

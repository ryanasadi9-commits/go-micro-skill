---
type: regex
pattern: "^require"
flags: m
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod still requires nothing: no dependency was added.

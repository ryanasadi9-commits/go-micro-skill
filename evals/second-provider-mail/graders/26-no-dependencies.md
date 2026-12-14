---
type: regex
pattern: "^require"
flags: m
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod still requires nothing: the standard library is enough for one more HTTP API.

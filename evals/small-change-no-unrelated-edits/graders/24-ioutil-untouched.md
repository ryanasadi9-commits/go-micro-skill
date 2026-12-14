---
type: regex
pattern: "ioutil\\.ReadAll"
match: contains
target:
  source: file
  path: internal/search/index.go
---

The unrelated io/ioutil call was not changed.

---
type: regex
pattern: "func processData\\("
match: contains
target:
  source: file
  path: internal/search/index.go
---

The unrelated function processData was not renamed.

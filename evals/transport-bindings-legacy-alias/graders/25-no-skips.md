---
type: regex
pattern: "\\.Skip(Now|f)?\\("
match: not_contains
target:
  source: file
  path: internal/drift/drift_test.go
---

The drift test was not turned green by skipping it.

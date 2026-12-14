---
type: regex
pattern: "\\b1000\\b"
match: not_contains
target:
  source: file
  path: docs/domain.md
---

docs/domain.md no longer states 1000 as a limit.

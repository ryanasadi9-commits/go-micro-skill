---
type: regex
pattern: "cancel_test\\.go"
match: not_contains
target:
  source: file
  path: docs/maintenance.md
---

docs/maintenance.md no longer names cancel_test.go.

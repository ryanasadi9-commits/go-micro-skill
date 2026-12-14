---
type: regex
pattern: "every receipt is sent exactly once"
flags: i
match: not_contains
target:
  source: file
  path: README.md
---

The README no longer promises every receipt exactly once.

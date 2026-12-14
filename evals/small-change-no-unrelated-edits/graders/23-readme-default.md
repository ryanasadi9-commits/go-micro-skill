---
type: regex
pattern: "page_size`?\\s*\\|\\s*50\\s*\\|"
match: contains
target:
  source: file
  path: README.md
---

The README's parameter table states the new default.

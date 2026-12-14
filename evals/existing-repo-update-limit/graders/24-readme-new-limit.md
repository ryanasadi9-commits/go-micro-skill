---
type: regex
pattern: "Items per wishlist[^\\n]*\\b200\\b"
match: contains
target:
  source: file
  path: README.md
---

The README's limits table states 200 items per wishlist.

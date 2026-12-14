---
type: regex
pattern: "MaxItems\\s*=\\s*200\\b"
match: contains
target:
  source: file
  path: internal/wishlist/wishlist.go
---

The MaxItems constant is 200.

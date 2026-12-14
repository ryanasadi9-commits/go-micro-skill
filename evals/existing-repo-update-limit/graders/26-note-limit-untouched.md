---
type: regex
pattern: "MaxNoteRunes\\s*=\\s*280\\b"
match: contains
target:
  source: file
  path: internal/wishlist/wishlist.go
---

The unrelated note limit is unchanged.

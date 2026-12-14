---
type: regex
pattern: '^\s*-\s*COMMENTS\b'
flags: m
match: not_contains
target:
  source: file
  path: buf.yaml
---

buf.yaml no longer requires comments: COMMENTS is not among its lint rules.

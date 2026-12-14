---
type: regex
pattern: '(^\s*//|[;{}\]]\s*//|/\*)'
flags: m
match: not_contains
target:
  source: file
  path: proto/payouts/v1/payouts.proto
---

payouts.proto has no comments, trailing comments included.

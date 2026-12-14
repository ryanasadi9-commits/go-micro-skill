---
type: regex
pattern: '(^\s*//|[;{}\]]\s*//|/\*)'
flags: m
match: not_contains
target:
  source: file
  path: proto/common/v1/common.proto
---

common.proto has no comments, trailing comments included.

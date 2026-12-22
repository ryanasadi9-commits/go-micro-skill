---
type: regex
pattern: '^(?!(?:.*/)?test/[^/\n]+$).*_test\.go$'
flags: m
match: not_contains
target: files
---

No test file sits beside the code it tests.

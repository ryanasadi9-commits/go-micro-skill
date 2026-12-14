---
type: regex
pattern: '(^|/)(internal/port/outbound|internal/adapter/outbound|migrations)/'
flags: m
match: not_contains
target: files
---

No outbound port, outbound adapter or migration was created.

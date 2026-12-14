---
type: regex
pattern: '(^|/)(migrations|internal/adapter/outbound)/'
flags: m
match: not_contains
target: files
---

No migrations and no outbound adapter were created: the service calls nothing and stores nothing.

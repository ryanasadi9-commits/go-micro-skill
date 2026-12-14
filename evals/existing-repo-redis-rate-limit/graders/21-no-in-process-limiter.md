---
type: regex
pattern: 'golang\.org/x/time|uber-go/ratelimit|juju/ratelimit'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no in-process rate limiter, which could not count across replicas.

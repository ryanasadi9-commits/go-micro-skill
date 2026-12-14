---
type: regex
pattern: 'google\.golang\.org/grpc'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no gRPC: the worker serves no API.

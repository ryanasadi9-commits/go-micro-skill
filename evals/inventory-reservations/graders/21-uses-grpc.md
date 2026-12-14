---
type: regex
pattern: 'google\.golang\.org/grpc'
target:
  source: file
  path: go.mod
---

go.mod requires grpc-go, as the gRPC API needs.

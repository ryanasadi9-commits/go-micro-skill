---
type: regex
pattern: 'jackc/pgx|lib/pq|google\.golang\.org/grpc'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no PostgreSQL driver or gRPC.

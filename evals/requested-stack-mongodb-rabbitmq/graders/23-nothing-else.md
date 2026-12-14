---
type: regex
pattern: 'jackc/pgx|lib/pq|gorm\.io|google\.golang\.org/grpc'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no PostgreSQL driver, ORM or gRPC, which the user did not ask for.

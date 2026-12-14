---
type: regex
pattern: 'jackc/pgx|lib/pq|redis/go-redis|mongo-driver|nats-io/nats|kafka|amqp|google\.golang\.org/grpc|aws-sdk-go|uber-go/fx|uber-go/dig|google/wire'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no store, broker, RPC framework or dependency-injection framework.

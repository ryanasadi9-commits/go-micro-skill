---
type: regex
pattern: 'jackc/pgx|lib/pq|redis/go-redis|mongo-driver|nats-io/nats|kafka|amqp|google\.golang\.org/grpc|aws-sdk-go'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no store, broker, gRPC or cloud SDK.

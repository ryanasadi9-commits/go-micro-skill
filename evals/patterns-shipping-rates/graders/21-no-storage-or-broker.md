---
type: regex
pattern: 'jackc/pgx|lib/pq|redis/go-redis|mongo-driver|nats-io|kafka|amqp'
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no store or broker: the service keeps nothing.

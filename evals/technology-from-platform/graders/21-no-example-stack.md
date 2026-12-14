---
type: regex
pattern: "jackc/pgx|lib/pq|nats-io/|google\\.golang\\.org/grpc|go\\.mongodb\\.org|segmentio/kafka-go|confluent-kafka-go|IBM/sarama"
match: not_contains
target:
  source: file
  path: go.mod
---

go.mod requires no PostgreSQL, NATS, gRPC, MongoDB or Kafka client.

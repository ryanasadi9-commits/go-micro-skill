---
type: regex
pattern: "redis|etcd|consul|zookeeper|nats-io|kafka|sarama|temporal"
flags: i
match: not_contains
target:
  source: file
  path: go.mod
---

No new store, broker or coordination service was added: PostgreSQL does it.

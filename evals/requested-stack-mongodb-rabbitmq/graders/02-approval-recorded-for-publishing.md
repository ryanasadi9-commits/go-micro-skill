---
type: llm
focus: trace
weight: 1
---

An approval reaches RabbitMQ even if RabbitMQ was down at the time: the event is recorded in MongoDB atomically with the approval, in the same document or within a transaction, and a relay publishes it later.

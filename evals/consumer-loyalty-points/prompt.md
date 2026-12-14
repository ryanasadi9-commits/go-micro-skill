---
tags: [skill-creator, build]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We publish order.paid events to Kafka (topic orders.paid, 12 partitions). Each event is JSON with event_id, tenant_id, customer_id, amount_cents and paid_at. I need a Go worker that awards loyalty points, 1 point per 100 cents, into our loyalty PostgreSQL database. Events can be duplicated and can arrive out of order. Please write the worker as module github.com/acme/loyalty in this directory; use franz-go or segmentio/kafka-go, whichever you prefer.

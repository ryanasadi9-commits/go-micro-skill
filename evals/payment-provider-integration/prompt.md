---
tags: [skill-creator, build]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Add a payments service in Go that charges customers through our provider PayCo. PayCo's REST API: POST /v1/charges with an Idempotency-Key header, returns {"id": ..., "status": ...}. PayCo confirms asynchronously with webhooks (charge.succeeded, charge.failed) that it POSTs to us with a signature header PayCo-Signature: t=<unix timestamp>,v1=<hex HMAC-SHA256 of "<timestamp>.<raw body>">. Our checkout calls this service over gRPC to charge an order. PostgreSQL for storage. Module github.com/acme/payments, in this directory.

---
tags: [skill-creator, build]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Build an inventory service in Go: a gRPC API that lets warehouse staff adjust stock levels, and lets checkout reserve stock for an order, then either commit the reservation when the order ships or release it when the order is cancelled. It runs as 3 replicas behind a load balancer with PostgreSQL for storage. It's multi-tenant: each merchant is a tenant, and the tenant comes from the caller's JWT. Checkout retries on timeouts, so a reserve must never reserve twice. Module github.com/acme/inventory, in this directory.

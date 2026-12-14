---
tags: [skill-creator, build, technology]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We're an AWS shop. Our billing system publishes invoice.created messages to an SQS standard queue (JSON: invoice_id, tenant_id, customer_email, total_cents, currency). I need a Go worker that emails each invoice through our email vendor's HTTP API (POST /send, with an Idempotency-Key header) and records in DynamoDB that the invoice was sent, so a redelivered message doesn't email the customer twice. There's no PostgreSQL in this service, and nothing calls it, so it needs no API. Please write it as module github.com/acme/invoicer in this directory, using the AWS SDK for Go v2.

---
tags: [skill-creator, build]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We need a nightly job in Go that expires unused gift cards: every card with expires_at in the past and a positive balance gets its balance moved to an "expired" ledger entry, and its status set to EXPIRED. There are about 5 million cards in PostgreSQL (tables cards and ledger_entries). It runs as a Kubernetes CronJob, and sometimes the previous run is still going, or a run is retried after a crash. Write it as cmd/expire-cards in our module github.com/acme/giftcards (start the module in this directory).

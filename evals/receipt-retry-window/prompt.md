---
tags: [skill-creator, change, idempotency, consumer]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Support says some customers got the same receipt email twice after last week's outage at our mail provider, which lasted about 30 hours. That night ops also switched MAIL_PROVIDER to backupmail for a while, and the dead-letter stream was briefly unavailable too. Our README promises every receipt exactly once. Find out how the duplicates happened, fix it, and make the README say what we can actually promise.

Input files: go.mod, README.md, internal/notify/notify.go, internal/notify/memstore.go, internal/notify/notify_test.go, internal/consumer/consumer.go, internal/config/config.go

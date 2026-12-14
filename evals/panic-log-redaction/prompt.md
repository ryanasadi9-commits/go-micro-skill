---
tags: [skill-creator, review, security, consumer]
max_turns: 40
timeout_seconds: 1200
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Security flagged our billing worker: when a job panicked last week, a customer's email address and card fingerprint ended up in our log platform. Fix the panic logging in internal/worker and make sure it can't come back. On-call still needs enough in the log to find the bug.

Input files: go.mod, internal/worker/worker.go, internal/worker/worker_test.go

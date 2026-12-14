---
tags: [skill-creator, docs, worker]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Nobody ever wrote docs for the suspender worker, and the team taking it over next month keeps asking how it works and what to do when it breaks. Can you write the docs that a new teammate and whoever is on call will need?

Input files: go.mod, go.sum, cmd/suspender/main.go, internal/suspender/config.go, internal/suspender/event.go, internal/suspender/accounts.go, internal/suspender/worker.go, internal/suspender/worker_test.go

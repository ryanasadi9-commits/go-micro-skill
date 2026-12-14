---
tags: [skill-creator, change, naming]
max_turns: 50
timeout_seconds: 1200
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

New people on the team keep getting confused by our subscriptions code. The same thing is called a subscription, a membership or a sub, `GetPlan` returns a subscription, and nobody can tell what `ProcessData` does. Please make the naming consistent and idiomatic, and add a short glossary to the README. The mobile apps already call the HTTP API, so it has to keep working exactly as it does now.

Input files: go.mod, README.md, cmd/subscriptions/main.go, internal/billing/billing.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go

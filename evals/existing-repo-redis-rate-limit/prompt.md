---
tags: [skill-creator, change, technology]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Partners are hammering our link API. Please add a rate limit on creating links: each API key may create at most 100 links per minute, counted across all our replicas. Over the limit, answer 429 with a Retry-After header. Keep it consistent with the existing code.

Input files: go.mod, go.sum, README.md, cmd/links/main.go, internal/links/link.go, internal/links/store.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go

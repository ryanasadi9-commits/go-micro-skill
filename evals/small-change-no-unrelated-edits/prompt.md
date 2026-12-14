---
tags: [skill-creator, change, simplicity]
max_turns: 30
timeout_seconds: 600
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Quick one: product search returns 20 results per page by default, and the mobile team wants 50. Can you change that?

Input files: go.mod, README.md, api/openapi.yaml, cmd/search/main.go, internal/search/index.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go

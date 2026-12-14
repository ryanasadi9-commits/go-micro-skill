---
tags: [skill-creator, change]
max_turns: 50
timeout_seconds: 1200
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

This is our catalog service. Please add the ability to archive a product: archived products disappear from the list endpoint by default but can still be fetched by ID, and archiving an already archived product should be fine. Keep it consistent with how the code is written now.

Input files: go.mod, README.md, cmd/catalog/main.go, internal/catalog/product.go, internal/catalog/store.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go

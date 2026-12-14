---
tags: [skill-creator, change, docs]
max_turns: 40
timeout_seconds: 900
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Product wants wishlists to hold up to 200 items instead of 50. Also, when a wishlist is full the error just says "too many items", which confuses people: make it tell them what the limit is.

Input files: go.mod, README.md, api/openapi.yaml, cmd/wishlists/main.go, internal/wishlist/wishlist.go, internal/wishlist/store.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go, internal/httpapi/docs_test.go

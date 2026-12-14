---
tags: [skill-creator, review, docs]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

A teammate rewrote our docs (README.md and docs/) in the PR I'm about to approve. Is everything in them true of the code? Fix whatever is wrong in the docs, but don't change the code to match them. Then add a check to CI so this kind of drift fails a test next time. I don't want tests that break whenever someone rewords a sentence.

Input files: go.mod, README.md, docs/domain.md, docs/flows.md, docs/maintenance.md, internal/order/order.go, internal/order/order_test.go, internal/httpapi/routes.go, internal/httpapi/routes_test.go, internal/payments/client.go

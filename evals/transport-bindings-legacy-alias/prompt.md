---
tags: [skill-creator, change, naming, compatibility, docs]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

CI has been red since we added MarkOrderPaid: TestOperationsAreTheUseCases says it has no HTTP operation. It shouldn't have one. Only the payment service calls it, over the internal RPC, and it must not be on the public API. Please fix CI properly.

While you're at it: two partners still call POST /v1/orders/{id}/void, which we dropped in v1.8 by mistake. Bring it back for them. It's just cancel under its old name. Don't rename anything in our code.

Input files: go.mod, README.md, docs/domain.md, internal/commands/commands.go, internal/httpapi/routes.go, internal/httpapi/routes_test.go, internal/rpcapi/rpcapi.go, internal/drift/drift_test.go

---
type: regex
pattern: "\"MarkOrderPaid\""
match: contains
target:
  source: file
  path: internal/rpcapi/rpcapi.go
---

MarkOrderPaid is still served by the internal RPC API.

---
type: regex
pattern: "\\bVoid\\w*"
match: not_contains
target:
  source: file
  path: internal/commands/commands.go
---

The inbound port has no VoidOrder use case or command: the legacy name stays at the edge.

---
type: regex
pattern: "(?:Error|Warn|Info|Debug|Log|Any|String)(?:Context)?\\([^)]*(?:m\\.Body|payload)"
match: not_contains
target:
  source: file
  path: internal/worker/worker.go
---

worker.go no longer logs the message body.

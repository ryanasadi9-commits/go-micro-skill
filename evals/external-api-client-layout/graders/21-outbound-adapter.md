---
type: regex
pattern: '(^|/)internal/adapter/outbound/[a-z0-9_]+/[^/\n]+\.go$'
flags: m
target: files
---

An outbound adapter package exists beside the pkg client.

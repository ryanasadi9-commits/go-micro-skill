---
type: regex
pattern: '(^|/)internal/adapter/outbound/(?!postbox/)[a-z0-9_]+/[^/\n]+\.go$'
flags: m
target: files
---

The files include a Go file in a new outbound adapter package beside postbox.

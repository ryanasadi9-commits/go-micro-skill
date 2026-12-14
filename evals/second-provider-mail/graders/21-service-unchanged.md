---
type: regex
pattern: "mailwave|postbox"
flags: i
match: not_contains
target:
  source: file
  path: internal/service/receipts.go
---

The service names no provider: it still sees one client.MailClient.

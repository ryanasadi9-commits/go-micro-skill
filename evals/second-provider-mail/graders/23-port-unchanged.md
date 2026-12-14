---
type: regex
pattern: "Send\\(ctx context\\.Context, r domain\\.Receipt\\) \\(providerRef string, err error\\)"
target:
  source: file
  path: internal/port/outbound/client/mail.go
---

The port keeps its method: the guarantee did not change.

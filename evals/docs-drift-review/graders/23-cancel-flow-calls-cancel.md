---
type: regex
pattern: "## CancelOrder\\n(?:(?!\\n## )[\\s\\S])*```mermaid(?:(?!\\n## )[\\s\\S])*\\bCancelOrder\\b"
match: contains
target:
  source: file
  path: docs/flows.md
---

The CancelOrder section has a diagram that names CancelOrder.

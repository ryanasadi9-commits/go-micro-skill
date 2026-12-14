---
type: regex
pattern: "\\b[A-Z][A-Z0-9_]*TENANT[A-Z0-9_]*\\b"
target:
  source: file
  path: README.md
---

README.md documents the variable that lists the EU tenants.

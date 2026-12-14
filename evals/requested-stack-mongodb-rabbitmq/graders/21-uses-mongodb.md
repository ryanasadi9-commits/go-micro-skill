---
type: regex
pattern: 'go\.mongodb\.org/mongo-driver'
target:
  source: file
  path: go.mod
---

go.mod requires the official MongoDB driver.

---
type: regex
pattern: 'twmb/franz-go|segmentio/kafka-go'
target:
  source: file
  path: go.mod
---

go.mod requires franz-go or kafka-go, as the user allowed.

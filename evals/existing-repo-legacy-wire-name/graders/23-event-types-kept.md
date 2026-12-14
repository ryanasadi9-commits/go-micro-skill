---
type: regex
pattern: "consignment\\.booked,consignment\\.picked_up"
match: contains
target:
  source: file
  path: internal/httpapi/handlers_test.go
---

The test still expects the published event types consignment.booked and consignment.picked_up.

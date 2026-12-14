---
type: regex
pattern: "MaxQuantity\\s*=\\s*10000"
match: contains
target:
  source: file
  path: internal/order/order.go
---

MaxQuantity is still 10000: the code was not changed to match the docs.

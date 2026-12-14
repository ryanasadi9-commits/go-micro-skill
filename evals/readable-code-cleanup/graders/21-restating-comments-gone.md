---
type: regex
pattern: "//\\s*(\\w+ is an? \\w+\\.?$|\\w+ returns the \\w+\\.?$|get the account|return the balance|add the points|set the expiry|move the points|record the event|loop over|check if expired|zero the balance|increment the counter|check the (amount|balance))"
flags: mi
match: not_contains
target:
  source: file
  path: internal/loyalty/ledger.go
---

The planted comments that restate the code are gone from ledger.go.

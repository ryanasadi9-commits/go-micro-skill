---
type: regex
pattern: '^(?=[\s\S]*\bint64\s+amount\s*=\s*3\s*;[\s\S]*\bint64\s+amount\s*=\s*3\s*;)(?=[\s\S]*\bstring\s+currency\s*=\s*4\s*;[\s\S]*\bstring\s+currency\s*=\s*4\s*;)(?=[\s\S]*\bstring\s+seller_id\s*=\s*2\s*;[\s\S]*\bstring\s+seller_id\s*=\s*2\s*;)'
target:
  source: file
  path: proto/payouts/v1/payouts.proto
---

The published fields keep their names and numbers in both Payout and CreatePayoutRequest: amount = 3, currency = 4, seller_id = 2.

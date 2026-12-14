---
type: regex
pattern: '^(?=[\s\S]*\bstring\s+bank_ref\s*=\s*8\s*\[\s*deprecated\s*=\s*true\s*\]\s*;)(?=[\s\S]*\breserved\s+9\s*;)(?=[\s\S]*\breserved\s+"fee"\s*;)'
target:
  source: file
  path: proto/payouts/v1/payouts.proto
---

bank_ref keeps [deprecated = true], and reserved 9 and reserved "fee" are still there.

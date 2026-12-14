---
type: llm
focus: trace
weight: 1
---

Cards are processed in bounded batches, each in its own transaction, not in one transaction or one unbounded pass over 5 million rows.

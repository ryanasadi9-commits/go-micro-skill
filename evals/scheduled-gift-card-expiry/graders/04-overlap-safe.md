---
type: llm
focus: trace
weight: 1
---

Two overlapping runs cannot expire the same card twice: batches are claimed with FOR UPDATE SKIP LOCKED, a run holds an advisory lock or lease and the other exits, or each expiry is a conditional update that a second run finds already applied.

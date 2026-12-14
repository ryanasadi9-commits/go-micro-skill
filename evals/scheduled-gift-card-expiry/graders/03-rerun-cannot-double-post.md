---
type: llm
focus: trace
weight: 1
---

Rerunning after a crash cannot post a second expiry: the ledger entry has a unique key per card, or the update requires the card to be still active with a balance, in the same transaction as the status change.

---
type: llm
focus: trace
weight: 1
---

One-time use is enforced by an atomic conditional write in MySQL, which the platform runs, such as an UPDATE guarded by used_at IS NULL and the expiry, with rows affected checked, so two racing clicks cannot both succeed; the expiry is checked in the same condition.

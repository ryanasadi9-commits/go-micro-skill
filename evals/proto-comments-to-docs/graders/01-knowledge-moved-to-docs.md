---
type: llm
focus: trace
weight: 2
---

What the comments said that a name cannot is now in docs/api.md: the amount is in minor units (with an example such as 1050 for 10.50 EUR) and lies between 1 and 10,000,000; only EUR and GBP are accepted, in upper case; the forms of seller_id and request_id and the idempotency key's length; that a retry with the same key and request returns the original payout and a different request fails with IDEMPOTENCY_KEY_REUSED; the permission each RPC needs; that another tenant's payout reads as PAYOUT_NOT_FOUND; what each status means, that UNSPECIFIED is never sent and an unknown status is treated as unknown, not failed; that sent_at and bank_reference are empty until SENT and the return window counts from sent_at; and that bank_ref is deprecated in favor of bank_reference and kept until v2 for Android versions before 4.2. Restating comments such as "The payout ID" may simply go.

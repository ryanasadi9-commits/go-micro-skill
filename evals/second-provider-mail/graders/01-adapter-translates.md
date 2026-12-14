---
type: llm
focus: trace
weight: 1
---

A new outbound adapter package implements client.MailClient for Mailwave and keeps its terms inside the adapter. It sends X-Api-Key from a secret, sets X-Request-Key to the receipt key, and maps the body fields. It reads email_id from a 202 as the provider reference, and turns 400 and 422 into domain.ErrMessageRejected and 429, 5xx, network errors and timeouts into domain.ErrProviderUnavailable.

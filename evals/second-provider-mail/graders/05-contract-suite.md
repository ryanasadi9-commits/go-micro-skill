---
type: llm
focus: trace
weight: 1
---

One contract suite beside the port states what every MailClient must do: a repeated send sends one email and returns the same reference, a refusal is MESSAGE_REJECTED, an outage or a timeout is PROVIDER_UNAVAILABLE. The tests of both the Postbox and the Mailwave adapters run it against a stub of their API. The router has its own test, which shows that each tenant reaches its provider and that a Mailwave failure is not retried at Postbox.

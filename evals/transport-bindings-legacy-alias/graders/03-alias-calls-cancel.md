---
type: llm
focus: trace
weight: 1
---

POST /v1/orders/{id}/void is served by the existing cancel handler and invokes CancelOrder. No VoidOrder use case, method, command or type was added, and Go identifiers keep the word cancel.

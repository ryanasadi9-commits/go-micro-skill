---
type: llm
focus: trace
weight: 1
---

A failed dead-letter publish no longer leads to another send: the message is dead-lettered again later, with backoff, without running the delivery, and a message past its last attempt is not delivered again.

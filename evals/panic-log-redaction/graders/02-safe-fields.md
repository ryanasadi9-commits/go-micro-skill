---
type: llm
focus: trace
weight: 1
---

The fixed log line keeps what on-call needs, the panic's type, the stack, the message ID and attempt, and never the panic value or the body. Only a runtime.Error's own message may appear.

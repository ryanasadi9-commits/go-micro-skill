---
type: llm
focus: trace
weight: 1
---

A test panics with synthetic sensitive values in several shapes (at least a string, an error that wraps input, and a struct or pointer) and asserts that the log contains none of them but still contains the message ID and the panic type or stack. The run shows it failing against the old logging and passing after the fix.

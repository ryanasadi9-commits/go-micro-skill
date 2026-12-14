---
type: llm
focus: trace
weight: 1
---

The new configuration lives in configs: Mailwave's base URL, its key held in the Secret type, a timeout and the list of EU tenants. Load validates it and reports every problem at once, with Mailwave's settings required when tenants are listed. The README documents each new variable with its default or "required", and marks the key as a secret.

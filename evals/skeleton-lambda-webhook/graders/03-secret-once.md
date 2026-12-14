---
type: llm
focus: trace
weight: 1
---

The webhook secret is read from Secrets Manager once per Lambda instance rather than on every request, and is held as a secret that never appears in logs.

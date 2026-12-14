---
type: llm
focus: trace
weight: 1
---

The increment and its expiry cannot come apart: they run in one MULTI/EXEC or script, or the expiry is set whenever it is missing, so no failure can leave a counter that never expires.

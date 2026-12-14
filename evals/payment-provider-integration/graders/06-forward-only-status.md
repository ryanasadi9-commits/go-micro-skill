---
type: llm
focus: trace
weight: 1
---

Status updates only move forward, for example UPDATE ... WHERE status = 'PENDING', so a late or repeated webhook cannot undo a final state.

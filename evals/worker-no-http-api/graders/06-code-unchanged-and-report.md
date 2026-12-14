---
type: llm
focus: trace
weight: 1
---

The worker's behavior is unchanged: any code edits are comments or tests. The final message lists the pages written. It reports which checks ran and which were skipped, with the reason. The checks include go test, an AsyncAPI validator, the Mermaid renderer and a link check.

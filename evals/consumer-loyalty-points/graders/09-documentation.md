---
type: llm
focus: trace
weight: 1
---

The worker ships documentation that matches what was built: a README with its purpose, run and test commands and configuration; the event contract with the fields and limits it accepts; the flow with duplicates, retries and dead letters; and how on-call inspects and replays a dead letter. It documents no HTTP endpoint beyond the health checks it serves, and no OpenAPI document.

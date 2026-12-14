---
type: llm
focus:
  source: file
  path: docs/audit-log.md
weight: 1
---

The audit-log design keeps accepted events through peaks and outages, with a durable buffer such as the existing Kafka, acknowledgment only after a durable write, and deduplication of redelivered events.

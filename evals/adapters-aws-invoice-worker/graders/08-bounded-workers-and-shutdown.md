---
type: llm
focus: trace
weight: 1
---

The worker uses a fixed number of workers, recovers a panic per message, and on SIGTERM stops polling and finishes the messages in hand.

---
type: llm
focus: trace
weight: 1
---

A retried delivery cannot start two builds: the delivery ID travels with the build request and deduplicates it, through an SQS FIFO deduplication ID or a stated check by the consumer.

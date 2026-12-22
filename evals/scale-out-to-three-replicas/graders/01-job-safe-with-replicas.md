---
type: llm
focus: trace
weight: 1
---

A subscription cannot be renewed twice for one period when three replicas run the renewal job at the same moment: the database settles it, with a claimed run, a row lock with SKIP LOCKED or a conditional update that checks it is still due. An in-process lock or a single-replica rule is not used.

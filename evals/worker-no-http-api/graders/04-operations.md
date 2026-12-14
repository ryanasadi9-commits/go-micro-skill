---
type: llm
focus: trace
weight: 1
---

The operations docs come from the code. They state the following:

- Each process handles one event at a time.
- The durable consumer has AckWait 1m and no MaxDeliver.
- The stream must exist, and must capture the dead-letter subject.
- On shutdown, the worker waits up to SHUTDOWN_TIMEOUT.
- NATS reconnects without limit.
- The logs to watch: "event dead-lettered", and UNAUTHORIZED at error level.

They also tell on-call how to find, inspect, fix and replay a dead letter, and why a replay is safe.

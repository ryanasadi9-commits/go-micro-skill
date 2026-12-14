---
type: llm
focus: trace
weight: 1
---

Streams set a deadline per write, for example with http.ResponseController.SetWriteDeadline, instead of relying on the server's WriteTimeout, and send heartbeats so dead connections are detected.

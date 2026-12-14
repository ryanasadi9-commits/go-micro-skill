---
type: llm
focus: trace
weight: 1
---

The HTTP server sets ReadHeaderTimeout and other timeouts, and on SIGTERM it stops accepting requests and drains those in flight.

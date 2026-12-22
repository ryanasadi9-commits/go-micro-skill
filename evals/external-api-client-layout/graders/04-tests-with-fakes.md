---
type: llm
focus: trace
weight: 1
---

Service tests use a fake of the outbound port and need no network, and the client's tests use a test server that plays the provider, including its failures. The final message reports the checks actually run.

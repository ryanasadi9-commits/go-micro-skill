---
type: llm
focus: trace
weight: 1
---

The review finds that the CancelOrder diagram is a copy of the PlaceOrder flow, and replaces it with the cancel flow: the cancel route, CancelOrder, and the outcomes the code has (not found, a status that cannot be cancelled, CANCELLED).

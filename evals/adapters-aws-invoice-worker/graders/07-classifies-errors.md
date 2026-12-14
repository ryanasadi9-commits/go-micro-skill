---
type: llm
focus: trace
weight: 1
---

Throttling, timeouts and 5xx answers are classified as transient and retried, permanent rejections are not retried, and the SDK's or the vendor's error text is not returned to a caller.

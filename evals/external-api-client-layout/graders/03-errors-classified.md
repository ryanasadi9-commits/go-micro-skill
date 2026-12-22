---
type: llm
focus: trace
weight: 1
---

Provider refusals (400, 422) become a business error with a stable reason, while 429, 5xx, network errors and timeouts become an unavailable error that the caller may retry, and other statuses such as 401 are internal errors whose text the caller does not see.

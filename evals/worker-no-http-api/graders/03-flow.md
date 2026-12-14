---
type: llm
focus: trace
weight: 1
---

A Mermaid diagram with text shows the flow from decide and handle. It shows the threshold, the PUT to the accounts API, and every outcome. A 2xx or a 409 is acknowledged. A malformed event, a 404 or a 400 or 422 is dead-lettered at once. A 401 or 403, a 429, a 5xx or a network error is retried after 5s, 10s, 20s, and so on, doubling up to 5m, and dead-lettered on attempt MAX_ATTEMPTS.

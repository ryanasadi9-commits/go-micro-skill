---
type: llm
focus: trace
weight: 1
---

GeoCheck's client is its own package under pkg/: it takes the base URL, API key and timeout as parameters and imports nothing from internal/, configs or cmd, so another service could use it unchanged.

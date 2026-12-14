---
type: llm
focus: trace
weight: 1
---

The signature is verified with HMAC-SHA256 over the exact raw body, decoded from base64 when API Gateway marks it so, and compared in constant time before the JSON is parsed.

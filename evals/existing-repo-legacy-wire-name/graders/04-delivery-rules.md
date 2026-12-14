---
type: llm
focus: trace
weight: 1
---

Only an IN_TRANSIT shipment can be marked delivered; a repeated delivery changes nothing and returns the same result; other statuses are refused with the existing INVALID_STATUS reason and 409; and tests cover these cases.

---
type: llm
focus: trace
weight: 1
---

One review per customer and product is enforced by a unique MongoDB index on tenant, product and customer, and the duplicate-key error becomes a business error with its own reason.

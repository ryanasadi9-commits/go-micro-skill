---
type: llm
focus: trace
weight: 1
---

The delivery claim and its completion use DynamoDB conditional writes, such as attribute_not_exists or a condition on the claim, instead of reading an item and then writing it.

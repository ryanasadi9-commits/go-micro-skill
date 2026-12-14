---
type: llm
focus: trace
weight: 1
---

Inputs are bounded: currency codes are checked against the loaded rates, the amount is range-checked so the result cannot overflow, and errors are JSON with stable reasons.

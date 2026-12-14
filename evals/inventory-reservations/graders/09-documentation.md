---
type: llm
focus: trace
weight: 1
---

The service ships documentation that matches what was built: a README with its purpose, run and test commands and configuration; a proto without comments, whose names say what each element is, and an RPC guide that describes every RPC (permission, retry behavior, errors), every field (units, bounds) and every enum value; the reserve, commit and release flow with its failure cases; and each error a caller can get, with what to do about it. Nothing is documented that was not built.

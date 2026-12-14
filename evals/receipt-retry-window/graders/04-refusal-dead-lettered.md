---
type: llm
focus: trace
weight: 1
---

A refused repeat is not resent automatically and not dropped silently: it goes to the dead-letter stream with a distinct reason, such as OUTCOME_UNKNOWN, for a person to check with the provider.

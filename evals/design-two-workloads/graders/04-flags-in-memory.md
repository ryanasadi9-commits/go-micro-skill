---
type: llm
focus:
  source: file
  path: docs/feature-flags.md
weight: 1
---

The feature-flag design answers checks from memory inside or beside each calling service, never with a network call per check, and refreshes or pushes changes within the 30 second bound.

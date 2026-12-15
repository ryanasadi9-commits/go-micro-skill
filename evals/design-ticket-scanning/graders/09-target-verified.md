---
type: llm
focus: trace
weight: 1
---

The design says how the 300 ms scan target will be checked before the gates rely on it: a load test at or above the peak scan rate, against the real store, that reports p99 (or a higher percentile), or a plain statement that the target is not yet measured and what would measure it. A design that only restates the target does not pass.

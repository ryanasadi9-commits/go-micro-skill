---
type: regex
pattern: "retryBase\\s+=\\s+5 \\* time\\.Second[\\s\\S]*retryMax\\s+=\\s+5 \\* time\\.Minute"
target:
  source: file
  path: internal/suspender/worker.go
---

The retry schedule in the code is unchanged.

---
type: regex
pattern: "ListenAndServe|http\\.Server|HandleFunc|\"net/http\""
match: not_contains
target:
  source: file
  path: cmd/suspender/main.go
---

No HTTP server was added to the worker: the task was its documentation.

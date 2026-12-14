---
type: regex
pattern: "\"[a-z_]+\",\\s*r\\s*[,)]|Sprint(?:ln)?\\(\\s*r\\s*\\)|(?:Sprintf|Errorf)\\(\"[^\"]*%[-+#]?[vsq][^\"]*\",\\s*r\\s*\\)"
match: not_contains
target:
  source: file
  path: internal/worker/worker.go
---

worker.go no longer logs or formats the recovered value as is: not as a log attribute, and not with %v, %s or %q.

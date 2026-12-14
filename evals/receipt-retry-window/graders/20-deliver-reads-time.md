---
type: regex
pattern: "\\.Sub\\(|time\\.Since\\(|\\.After\\(|\\.Before\\("
match: contains
target:
  source: file
  path: internal/notify/notify.go
---

Deliver compares times: a repeat depends on when the first attempt started.

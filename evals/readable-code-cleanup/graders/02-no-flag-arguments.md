---
type: llm
focus: trace
weight: 1
---

No function takes a boolean that switches its behavior: the bonus and the recorded event are chosen by separate functions, a named type or a named struct field, so each call site says what it does without a comment.

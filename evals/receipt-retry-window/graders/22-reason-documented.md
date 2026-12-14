---
type: regex
pattern: "\\b(?:[A-Z]+_)*(?:UNKNOWN|UNCERTAIN|AMBIGUOUS|UNCONFIRMED|EXPIRED)(?:_[A-Z]+)*\\b"
match: contains
target:
  source: file
  path: README.md
---

The README documents a dead-letter reason, in UPPER_SNAKE, that names an uncertain outcome or an expired window, such as OUTCOME_UNKNOWN.

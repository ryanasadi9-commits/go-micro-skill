---
type: regex
pattern: "attempts|next_attempt|parked|CREATE INDEX"
flags: i
match: not_contains
target:
  source: file
  path: migrations/0001_init.up.sql
---

The migration that already ran was not edited.

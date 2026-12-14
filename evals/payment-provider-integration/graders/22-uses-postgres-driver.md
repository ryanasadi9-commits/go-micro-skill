---
type: regex
pattern: 'jackc/pgx|lib/pq'
target:
  source: file
  path: go.mod
---

go.mod requires a PostgreSQL driver.

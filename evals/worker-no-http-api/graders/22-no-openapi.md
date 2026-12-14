---
type: regex
pattern: '^(?!.*node_modules)(.*/)?[^/\n]*(openapi|swagger)[^/\n]*\.(ya?ml|json)$'
flags: im
match: not_contains
target: files
---

No OpenAPI document was written: the worker serves no HTTP.

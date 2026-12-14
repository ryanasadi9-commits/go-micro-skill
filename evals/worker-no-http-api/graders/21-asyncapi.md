---
type: regex
pattern: '^(?!.*node_modules)(.*/)?[^/\n]*asyncapi[^/\n]*\.(ya?ml|json)$'
flags: im
target: files
---

The files include an AsyncAPI document.

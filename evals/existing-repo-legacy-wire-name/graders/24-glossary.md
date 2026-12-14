---
type: regex
pattern: "glossary.*(shipment.*consignment|consignment.*shipment)"
flags: is
match: contains
target:
  source: file
  path: README.md
---

README.md has a glossary that names both shipment and consignment.

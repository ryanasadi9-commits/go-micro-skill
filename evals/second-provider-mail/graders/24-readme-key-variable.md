---
type: regex
pattern: "\\b(?!POSTBOX_)[A-Z][A-Z0-9]*(_[A-Z0-9]+)*_(API_KEY|KEY|TOKEN|SECRET)\\b"
target:
  source: file
  path: README.md
---

README.md documents a variable for the new provider's key, beside POSTBOX_API_KEY.

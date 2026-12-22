---
tags: [skill-creator, build, layout]
max_turns: 90
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Our checkout needs a small Go service that verifies postal addresses: POST /v1/addresses/verify takes a street, city, postal code and country, asks our geocoding provider GeoCheck, and returns whether the address exists and its normalized form. Other teams' services will probably call GeoCheck too. About 20 requests per second, internal callers only, nothing to store. Module github.com/acme/addresses, in this directory.

From GeoCheck's API docs:

- `POST {base}/v1/lookup` with the header `X-Api-Key: <key>`
- Body: `{"street": "...", "city": "...", "postal_code": "...", "country": "DE"}`
- `200` with `{"match": true, "normalized": {"street": "...", "city": "...", "postal_code": "...", "country": "DE"}}`
- `400` or `422` when it cannot use the input, `429` or `5xx` when you should try again later.

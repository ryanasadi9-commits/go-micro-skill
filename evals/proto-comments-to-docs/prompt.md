---
tags: [skill-creator, change, readability, contracts]
max_turns: 40
timeout_seconds: 900
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

can you take all the comments out of our proto files, the common one and the payouts one? half of them just repeat the name and they make the contract hard to read. the naming and the docs should be enough for client teams to understand the api. the api docs are in docs/api.md

Input files: buf.yaml, README.md, docs/api.md, proto/common/v1/common.proto, proto/payouts/v1/payouts.proto

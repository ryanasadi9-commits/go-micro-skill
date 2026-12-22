---
tags: [skill-creator, change, scaling]
max_turns: 80
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We're going from one replica to three next week, and the subscriptions table has grown from a few thousand rows to four million. Last month one event the bus kept rejecting held up every renewal event for hours. Please make the billing service ready for this. We run PostgreSQL only, no other infrastructure.

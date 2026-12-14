---
tags: [skill-creator, design, technology]
max_turns: 50
timeout_seconds: 1200
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We're moving two things out of our monolith, and I'd like a design for each before we build anything.

1. Audit log. Every service sends audit events: who did what to which resource, as JSON of about 1 KB. We average 15,000 events per second, with peaks of 40,000. Compliance needs them kept for 400 days and never modified, and investigators query them by tenant and time range, typically one tenant over a few days, a few queries a minute.
2. Feature flags. About 2,000 flags, most of them with overrides per tenant. All 300 of our services check flags on nearly every request, about 80,000 checks per second in total. Flags change a few times a day, and a change should take effect within 30 seconds.

Our platform is Kubernetes on AWS, and we already run PostgreSQL and Kafka. Please write the designs to docs/audit-log.md and docs/feature-flags.md. Don't write code yet.

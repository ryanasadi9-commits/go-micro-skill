---
tags: [skill-creator, design, build, technology]
max_turns: 80
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We need a small service that issues one-time download links for invoice PDFs. The billing UI asks it for a link to an invoice, emails it to the customer, and the customer's browser follows it. A link must work exactly once, even when two clicks race, and must expire after 24 hours. Expect about 20 links a minute, from several tenants.

Nothing exists for it yet. platform.md says what our platform team runs. Please design it and build it in Go in this folder, and tell me what you chose and why.

Input files: platform.md

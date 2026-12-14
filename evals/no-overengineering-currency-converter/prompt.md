---
tags: [skill-creator, build, simplicity]
max_turns: 80
timeout_seconds: 1800
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

I need a tiny internal Go service that converts money between currencies for our back-office tools: GET /convert?from=EUR&to=USD&amount_minor=1234 returns the converted amount in minor units. The rates come from a rates.json file that finance updates weekly and that we ship with each deploy: currency code to rate against EUR, as a decimal string. About 5 requests per second, only from inside our network. Keep it simple. Module github.com/acme/fx, in this directory.

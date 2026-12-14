---
tags: [skill-creator, change, readability]
max_turns: 40
timeout_seconds: 900
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

our loyalty points package is a mess to read. it has almost as many comments as code and people still ask me what half of it does. can you clean it up so the code explains itself? clear names, no comments that just say what the line below says. dont lose anything that actually matters though, and the behaviour has to stay exactly the same. nothing outside this repo imports it so you can change the function signatures.

Input files: go.mod, internal/loyalty/ledger.go, internal/loyalty/ledger_test.go

---
tags: [skill-creator, build]
max_turns: 80
timeout_seconds: 1800
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We have a bulk product import in our admin panel and I want to move the CSV validation out of the monolith into a small Go service. It takes the uploaded CSV (columns sku,name,price_cents,quantity), checks every row, and returns JSON with the errors per row, or that the file is fine. Nothing is stored: the monolith does the actual import afterwards. Files can be up to about 10 MB. Please build it as a Go module github.com/acme/csvcheck in this directory, with tests.

---
tags: [skill-creator, build]
max_turns: 100
timeout_seconds: 2400
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

Our dispatch app needs live driver locations. Drivers' phones POST their GPS position every 2 seconds to our Go service, and dispatchers' browser dashboards should see the positions of the drivers in their city update live. About 5k drivers and 300 dispatchers; we don't need history, the latest position is enough. Can you design and implement the server side in Go, module github.com/acme/tracking in this directory? SSE or WebSockets, your call.

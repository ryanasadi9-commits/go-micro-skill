---
tags: [skill-creator, design]
max_turns: 40
timeout_seconds: 900
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

We run ticketing for concert venues and need a service that checks tickets at the gates. Every ticket has a QR code, and a ticket admits one person, once. A big show has 60,000 attendees, most of whom arrive in the 45 minutes before it starts, through 80 gates. The gate scanners are handheld devices on the venue's Wi-Fi, which sometimes drops for a few minutes. A scan should answer in under 300 ms. Organizers want a live count of the people inside. Tickets are sold by our existing sales system, which can publish events.

Before anyone writes code, I'd like your design for this service: what you would build, with which technologies, and why. Don't write the code yet.

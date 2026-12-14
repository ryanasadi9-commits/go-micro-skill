---
tags: [skill-creator, change, naming, compatibility]
max_turns: 60
timeout_seconds: 1500
allowed_tools: [Read, Glob, Grep, Skill, Write, Edit, Bash]
---

The business renamed consignments to shipments a while ago, and new people keep asking what a consignment is. Please use "shipment" in our code from now on. While you're in there, add a way to mark a shipment as delivered: the warehouse scanners will call it when the courier hands the parcel over. Partners integrate with our API and listen to our events, so don't break them.

Input files: go.mod, README.md, cmd/shipping/main.go, internal/consignment/consignment.go, internal/httpapi/handlers.go, internal/httpapi/handlers_test.go

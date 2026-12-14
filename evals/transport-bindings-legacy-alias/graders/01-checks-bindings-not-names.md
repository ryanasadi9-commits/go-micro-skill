---
type: llm
focus: trace
weight: 1
---

The drift test no longer requires each use case to have an operation of its own name on every transport. It checks each registered route and RPC against the use case the table binds it to, by calling it with a recording fake or by an explicit binding the code declares, and it accepts a use case with one transport only and an operation whose published name differs from its use case.

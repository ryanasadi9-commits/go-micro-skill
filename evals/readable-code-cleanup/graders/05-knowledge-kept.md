---
type: llm
focus: trace
weight: 1
---

The two pieces of knowledge that the old comments carried are still in the code: that balances are stored in tenths of a point and must never hold whole points (because of the 2019 import), and that Transfer locks the two accounts in ID order because opposite transfers would otherwise deadlock. Each is kept as a comment, a name or a test whose name states it.
